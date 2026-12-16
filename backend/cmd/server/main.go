package main

import (
	"log"
	"os"

	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/secret"
	"github.com/darkflare/backend/internal/server"
	"github.com/darkflare/backend/internal/store"
)

func main() {
	cfg := config.FromEnv()

	st, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()

	if err := st.Migrate(); err != nil {
		log.Fatalf("migrate database: %v", err)
	}
	box, err := secret.Load(cfg.TokenEncryptionKey, cfg.DatabasePath)
	if err != nil {
		log.Fatalf("token encryption: %v", err)
	}
	if err := st.SetBox(box); err != nil {
		log.Fatalf("encrypt stored credentials: %v", err)
	}

	addr := cfg.ListenAddr()
	if !config.Loopback(addr) && cfg.APIToken == "" {
		log.Fatal("BIND_ADDR is not loopback; set API_TOKEN")
	}
	srv := server.New(st, cfg)
	log.Printf("darkflare api listening on %s (db=%s)", addr, cfg.DatabasePath)
	if err := srv.Run(addr); err != nil {
		log.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}
