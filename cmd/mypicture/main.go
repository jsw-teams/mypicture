package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"mypicture/internal/config"
	"mypicture/internal/db"
	"mypicture/internal/web"
)

func main() {
	configPath := flag.String("config", "configs/config.json", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(stringsafe(cfg.DatabaseDSN)), 0o755); err != nil && filepath.Dir(stringsafe(cfg.DatabaseDSN)) != "." {
		log.Printf("warning: create db dir skipped: %v", err)
	}
	_ = os.MkdirAll(cfg.TempDir, 0o755)
	_ = os.MkdirAll(cfg.CacheDir, 0o755)

	store, err := db.Open(cfg.DatabaseDSN)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer store.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := store.Migrate(ctx); err != nil {
		log.Fatalf("migrate db: %v", err)
	}
	if err := store.MigrateAccountFiles(ctx); err != nil {
		log.Fatalf("migrate account files: %v", err)
	}

	renderer, err := web.NewRenderer()
	if err != nil {
		log.Fatalf("init templates: %v", err)
	}
	app := web.NewApp(cfg, store, renderer)

	srv := &http.Server{
		Addr:              cfg.BindAddr,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      180 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Printf("mypicture listening on %s", cfg.BindAddr)
	log.Fatal(srv.ListenAndServe())
}

func stringsafe(v string) string {
	if len(v) > 5 && v[:5] == "file:" {
		v = v[5:]
		if idx := len(v); idx > 0 {
			if q := filepath.Clean(v); q != "" {
				v = q
			}
		}
		if i := len(v); i > 0 {
			for j, ch := range v {
				if ch == '?' {
					return v[:j]
				}
			}
		}
	}
	return v
}
