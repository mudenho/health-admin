package main

import (
	"context"
	"health-admin/apps/api/internal/config"
	dbpkg "health-admin/apps/api/internal/db"
	"health-admin/apps/api/internal/httpapi"
	"health-admin/apps/api/internal/intelligence"
	"health-admin/apps/api/internal/storage"
	"log"
)

func main() {
	cfg := config.Load()

	db, err := dbpkg.Open(cfg.MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	store, err := storage.New(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket, cfg.S3UseSSL)
	if err != nil {
		log.Fatal(err)
	}
	if err := store.EnsureBucket(context.Background()); err != nil {
		log.Fatal(err)
	}

	intel := intelligence.New(cfg.IntelligenceURL)
	srv := httpapi.New(db, store, intel, cfg)
	log.Printf("health-admin api listening on :%s", cfg.Port)
	if err := srv.Router().Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
