package main

import (
	"context"
	"log"

	"morneven.com/backend/internal/canonsync"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/db"
)

func main() {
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

	res, err := canonsync.Sync(ctx, database.Pool, "src/seeds", "Miky")
	if err != nil {
		log.Fatalf("Canon sync failed: %v", err)
	}
	log.Printf("Canon sync complete: %+v", res)
}
