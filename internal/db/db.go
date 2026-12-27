package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	Pool *pgxpool.Pool

	readyMu    sync.Mutex
	readyOK    bool
	readyUntil time.Time
	readyWait  chan struct{}
}

// SanitizeDatabaseURL removes Prisma-specific query parameters (schema, connection_limit, etc.)
// that pgx/libpq rejects as unrecognized PostgreSQL runtime parameters, and translates ?schema=X
// into PostgreSQL's search_path parameter when search_path is not already set.
func SanitizeDatabaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	q := u.Query()
	prismaParams := []string{
		"schema",
		"connection_limit",
		"pool_timeout",
		"pgbouncer",
		"statement_cache_size",
		"socket_timeout",
	}
	schema := strings.TrimSpace(q.Get("schema"))
	changed := false
	for _, k := range prismaParams {
		if q.Has(k) {
			q.Del(k)
			changed = true
		}
	}
	if schema != "" && !q.Has("search_path") {
		q.Set("search_path", schema)
		changed = true
	}
	if !changed {
		return raw
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func Connect(ctx context.Context, databaseURL string, maxConns int) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(SanitizeDatabaseURL(databaseURL))
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = int32(maxConns)
	}
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.ConnectTimeout = 8 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	return &DB{Pool: pool}, nil
}

func (d *DB) Close() {
	if d != nil && d.Pool != nil {
		d.Pool.Close()
	}
}

// ProbeReady caches database readiness for 5 seconds and coalesces concurrent probes.
func (d *DB) ProbeReady(ctx context.Context) bool {
	if d == nil || d.Pool == nil {
		return false
	}
	now := time.Now()
	d.readyMu.Lock()
	if now.Before(d.readyUntil) {
		ok := d.readyOK
		d.readyMu.Unlock()
		return ok
	}
	if d.readyWait != nil {
		ch := d.readyWait
		d.readyMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		}
		d.readyMu.Lock()
		ok := d.readyOK
		d.readyMu.Unlock()
		return ok
	}
	ch := make(chan struct{})
	d.readyWait = ch
	d.readyMu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var one int
	err := d.Pool.QueryRow(probeCtx, "SELECT 1").Scan(&one)

	d.readyMu.Lock()
	d.readyOK = err == nil
	d.readyUntil = time.Now().Add(5 * time.Second)
	d.readyWait = nil
	close(ch)
	ok := d.readyOK
	d.readyMu.Unlock()
	return ok
}

// IsUnavailable reports whether err represents a transient connectivity or pool exhaustion error.
func IsUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "08000", "08001", "08003", "08004", "08006", "53300", "57P01", "57P02", "57P03":
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "closed pool")
}

// IsUniqueViolation reports PostgreSQL unique constraint violation (23505).
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

const createPrismaMigrationsSQL = `
CREATE TABLE IF NOT EXISTS "_prisma_migrations" (
    "id"                    VARCHAR(36) PRIMARY KEY NOT NULL,
    "checksum"              VARCHAR(64) NOT NULL,
    "finished_at"           TIMESTAMPTZ,
    "migration_name"        VARCHAR(255) NOT NULL,
    "logs"                  TEXT,
    "rolled_back_at"        TIMESTAMPTZ,
    "started_at"            TIMESTAMPTZ NOT NULL DEFAULT now(),
    "applied_steps_count"   INTEGER NOT NULL DEFAULT 0
);`

// RunMigrations applies pending prisma/migrations/*/migration.sql files in lexicographical order
// using Prisma's exact _prisma_migrations table schema so production databases remain drop-in compatible.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, migrationsDir string) (int, error) {
	if _, err := pool.Exec(ctx, createPrismaMigrationsSQL); err != nil {
		return 0, fmt.Errorf("ensure _prisma_migrations: %w", err)
	}

	applied := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT migration_name FROM "_prisma_migrations" WHERE finished_at IS NOT NULL AND rolled_back_at IS NULL`)
	if err != nil {
		return 0, fmt.Errorf("query applied migrations: %w", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return 0, err
		}
		applied[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		return 0, fmt.Errorf("read migrations dir %s: %w", migrationsDir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	count := 0
	for _, name := range names {
		if applied[name] {
			continue
		}
		sqlPath := filepath.Join(migrationsDir, name, "migration.sql")
		sqlBytes, err := os.ReadFile(sqlPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return count, fmt.Errorf("read migration %s: %w", name, err)
		}
		sum := sha256.Sum256(sqlBytes)
		checksum := hex.EncodeToString(sum[:])
		migID := uuid.NewString()

		tx, err := pool.Begin(ctx)
		if err != nil {
			return count, fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return count, fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO "_prisma_migrations" ("id", "checksum", "finished_at", "migration_name", "started_at", "applied_steps_count") VALUES ($1, $2, now(), $3, now(), 1)`,
			migID, checksum, name,
		); err != nil {
			_ = tx.Rollback(ctx)
			return count, fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return count, fmt.Errorf("commit migration %s: %w", name, err)
		}
		count++
	}
	return count, nil
}
