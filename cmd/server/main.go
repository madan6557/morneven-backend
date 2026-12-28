package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"morneven.com/backend/internal/activity"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/authorship"
	"morneven.com/backend/internal/botmanager"
	"morneven.com/backend/internal/chat"
	"morneven.com/backend/internal/commandcenter"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/contentstats"
	"morneven.com/backend/internal/db"
	"morneven.com/backend/internal/files"
	"morneven.com/backend/internal/gallery"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/lore"
	"morneven.com/backend/internal/management"
	"morneven.com/backend/internal/mapmod"
	"morneven.com/backend/internal/me"
	"morneven.com/backend/internal/memberbots"
	"morneven.com/backend/internal/news"
	"morneven.com/backend/internal/notifications"
	"morneven.com/backend/internal/personnel"
	"morneven.com/backend/internal/projects"
	"morneven.com/backend/internal/realtime"
	"morneven.com/backend/internal/scheduler"
	"morneven.com/backend/internal/security"
	"morneven.com/backend/internal/settings"
	"morneven.com/backend/internal/storage"
	"morneven.com/backend/internal/syncmod"
	"morneven.com/backend/internal/workspace"
)

var (
	buildVersion   = "1.0.0-rc.1"
	buildCommitSHA = ""
)

func main() {
	migrateOnly := flag.Bool("migrate-only", false, "Run Prisma-compatible SQL migrations and exit")
	probeEgress := flag.String("probe-egress", "", "Perform an outbound HTTPS GET through HTTPS_PROXY and exit")
	flag.Parse()

	if *probeEgress != "" {
		client := security.ProxyHTTPClient(8 * time.Second)
		resp, err := client.Get(*probeEgress)
		if err != nil {
			log.Printf("egress probe completed with error: %v", err)
			return
		}
		_ = resp.Body.Close()
		log.Printf("egress probe status: %d", resp.StatusCode)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Invalid environment variables: %v", err)
	}

	ctx := context.Background()
	database, err := db.Connect(ctx, cfg.DatabaseURL, cfg.PrismaConnLimit)
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}
	defer database.Close()

	if *migrateOnly {
		applied, err := db.RunMigrations(ctx, database.Pool, "prisma/migrations")
		if err != nil {
			log.Fatalf("Migration failed: %v", err)
		}
		log.Printf("Applied %d migrations", applied)
		return
	}

	if applied, err := db.RunMigrations(ctx, database.Pool, "prisma/migrations"); err != nil {
		log.Printf("Migration warning: %v", err)
	} else if applied > 0 {
		log.Printf("Applied %d pending database migrations", applied)
	}

	startedAt := time.Now().UTC()
	policy := security.NewPolicy(cfg)
	defense := security.NewActiveDefense(policy, database.Pool)
	auditor := security.NewAuditor(policy, database.Pool)
	limiters := security.NewLimiters(policy, defense, auditor)
	store := storage.NewService(cfg)
	hub := realtime.NewHub(cfg)
	visits := activity.NewSiteVisits(database.Pool)

	hooks := auth.Hooks{
		OnRegister: func(c context.Context, username, track string, level int) {
			chat.EnsureMemberships(c, database.Pool, username, track, level)
		},
		Notify: func(c context.Context, kind, title, body, recipient, sender, link string) {
			notifications.Create(c, database.Pool, kind, title, body, recipient, sender, link)
		},
		RecordSiteVisit:    visits.Record,
		InvalidateRealtime: hub.InvalidateSession,
		UserPresence:       hub.Presence,
	}

	authSvc := auth.NewService(cfg, database.Pool, policy, auditor, limiters, hooks)
	filesSvc := files.NewService(cfg, store, authSvc, auditor)
	projectsSvc := projects.NewService(cfg, database.Pool, authSvc)
	loreSvc := lore.NewService(database.Pool, authSvc)
	gallerySvc := gallery.NewService(database.Pool, authSvc)
	newsSvc := news.NewService(database.Pool, authSvc)

	mapSync := mapmod.NewSyncService(cfg, database.Pool)
	pulseHub := mapmod.NewPulseHub(cfg, func() {
		mapSync.InvalidateContextCache()
		mapSync.SyncEvents(context.Background())
	})

	r := chi.NewRouter()
	r.Use(httpapi.RequestIDMiddleware)
	r.Use(httpapi.SecurityHeadersMiddleware(cfg.IsProd()))
	r.Use(httpapi.CORSMiddleware(cfg.AllowsOrigin))
	r.Use(httpapi.Recoverer)
	r.Use(limiters.Global.Middleware)
	r.Use(httpapi.CompressionMiddleware)
	r.Use(security.GatewayMiddleware(policy, defense, auditor))

	pubBase := strings.TrimRight(cfg.LocalStorageBase, "/")
	r.With(limiters.PublicRead.Middleware).Get(pubBase+"/*", filesSvc.ServePublicStorage)
	r.Get("/ws", hub.HandleWS)

	healthHandler := func(w http.ResponseWriter, r *http.Request) {
		httpapi.OK(w, map[string]any{"status": "ok", "env": cfg.NodeEnv})
	}
	readyHandler := func(w http.ResponseWriter, r *http.Request) {
		if database.ProbeReady(r.Context()) {
			httpapi.OK(w, map[string]any{"status": "ready"})
			return
		}
		httpapi.Fail(w, http.StatusServiceUnavailable, "Database not ready", "SERVICE_UNAVAILABLE")
	}
	versionHandler := func(w http.ResponseWriter, r *http.Request) {
		isAuthenticated := false
		hdr := r.Header.Get("Authorization")
		token := ""
		if strings.HasPrefix(hdr, "Bearer ") {
			token = strings.TrimPrefix(hdr, "Bearer ")
		} else {
			token = httpapi.ReadCookie(r, "morneven_access_token")
		}
		if token != "" {
			if claims, err := auth.ParseAccessToken(cfg.JWTAccessSecret, token); err == nil && claims.ID != "" && claims.ID != "guest" {
				isAuthenticated = true
			}
		}
		if !cfg.ExposeVersionPublic && !isAuthenticated {
			httpapi.OK(w, map[string]any{"status": "ok"})
			return
		}
		ver := strings.TrimSpace(os.Getenv("BUILD_VERSION"))
		if ver == "" {
			ver = buildVersion
		}
		commit := strings.TrimSpace(os.Getenv("BUILD_COMMIT_SHA"))
		if commit == "" {
			commit = buildCommitSHA
		}
		payload := map[string]any{
			"service":      "morneven-backend",
			"runtime":      "go",
			"version":      ver,
			"buildVersion": ver,
			"startedAt":    httpapi.FormatISO(startedAt),
		}
		if commit != "" {
			payload["commitSha"] = commit
		}
		httpapi.OK(w, payload)
	}

	for _, prefix := range []string{"", "/api", "/v1"} {
		r.With(limiters.PublicRead.Middleware).Get(prefix+"/health", healthHandler)
		r.With(limiters.PublicRead.Middleware).Get(prefix+"/ready", readyHandler)
		r.With(limiters.PublicRead.Middleware).Get(prefix+"/version", versionHandler)
	}

	mountAPI := func(base string) {
		r.Route(base, func(api chi.Router) {
			api.With(limiters.Auth.Middleware).Mount("/auth", authSvc.Router())
			api.With(limiters.API.Middleware, httpapi.PublicEdgeCache).Mount("/projects", projectsSvc.Router())
			api.With(limiters.API.Middleware, httpapi.PublicEdgeCache).Mount("/lore", loreSvc.Router())
			api.With(limiters.API.Middleware, httpapi.PublicEdgeCache).Mount("/gallery", gallerySvc.Router())
			api.With(limiters.API.Middleware).Mount("/sync", syncmod.Router(database.Pool, authSvc))
			api.With(limiters.API.Middleware).Mount("/workspaces", workspace.Router(database.Pool, authSvc, cfg))
			api.With(limiters.PublicRead.Middleware, httpapi.PublicEdgeCache).Mount("/map", mapmod.Router(cfg, database.Pool, authSvc, mapSync, pulseHub))
			api.With(limiters.API.Middleware).Mount("/personnel", personnel.Router(database.Pool, authSvc, hub.Presence))
			api.With(limiters.Admin.Middleware).Mount("/settings", settings.Router(cfg, database.Pool, authSvc, store))
			api.With(limiters.PublicRead.Middleware, httpapi.PublicEdgeCache).Mount("/news", newsSvc.Router())
			api.With(limiters.Files.Middleware).Mount("/files", filesSvc.Router())
			api.With(limiters.Management.Middleware).Mount("/mgmt", management.Router(database.Pool, authSvc))
			api.With(limiters.Management.Middleware).Mount("/management", management.Router(database.Pool, authSvc))
			api.With(limiters.API.Middleware).Mount("/notifications", notifications.Router(database.Pool, authSvc))
			api.With(limiters.Chat.Middleware).Mount("/chat", chat.Router(database.Pool, authSvc, hub, cfg))
			api.With(limiters.API.Middleware).Mount("/me", me.Router(database.Pool, authSvc))
			api.With(limiters.PublicRead.Middleware, httpapi.PublicEdgeCache).Mount("/content-stats", contentstats.Router(database.Pool, authSvc))
			api.With(limiters.API.Middleware).Mount("/content-authorship", authorship.Router(database.Pool, authSvc))
			api.With(limiters.API.Middleware).Mount("/activity", activity.Router(database.Pool, authSvc))
			api.With(limiters.Admin.Middleware).Mount("/command-center", commandcenter.Router(database.Pool, authSvc))
			api.With(limiters.Security.Middleware).Mount("/security", security.Router(database.Pool, policy, defense, authSvc.Middleware, auth.Allow(auth.CanManageSecurity)))
			api.With(limiters.API.Middleware).Mount("/bot-manager/owned", memberbots.OwnedRouter(database.Pool, authSvc))
			if cfg.LegacyBotRuntime {
				api.With(limiters.API.Middleware).Mount("/bot-manager", botmanager.Router(cfg, database.Pool, authSvc, store))
			}
		})
	}
	mountAPI("/api")
	mountAPI("/v1")
	r.Mount("/v1/bot-runtime/jobs/{id}/content", memberbots.BotContentRouter(database.Pool))
	r.Mount("/v1/bot-runtime", memberbots.RuntimeRouter(database.Pool))
	r.Mount("/v1/bot-api/content", memberbots.BotAPIContentRouter(database.Pool))

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpapi.Fail(w, http.StatusNotFound, "Route not found", "NOT_FOUND")
	})

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	if cfg.Host == "::" {
		addr = fmt.Sprintf(":%d", cfg.Port)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       15 * time.Second,
		WriteTimeout:      0,
		MaxHeaderBytes:    64 << 10,
	}

	visitWorker := scheduler.Start(visits.Flush, 5*time.Second)
	mapSync.StartWorker()

	go func() {
		log.Printf("Morneven Go backend listening on %s", addr)
		defense.SyncFromDB(context.Background(), true)
		_ = authorship.AssignExistingContent(context.Background(), database.Pool, "Miky")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server failed: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	sig := <-stop
	log.Printf("%s received, shutting down gracefully...", sig)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	hub.CloseAll()
	visitWorker.Stop()
	mapSync.StopWorker()
	_ = srv.Shutdown(shutdownCtx)
	auditor.Flush(shutdownCtx)
	visits.Flush(shutdownCtx)
}
