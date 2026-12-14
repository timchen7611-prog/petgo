package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"wangmiao/pet-backend/internal/app"
	"wangmiao/pet-backend/internal/config"
	"wangmiao/pet-backend/internal/db"
)

func main() {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatal(err)
	}
	database, err := db.Open(cfg)
	if err != nil {
		log.Fatal(err)
	}
	application, err := app.New(cfg, database)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	application.StartScheduler(ctx)
	if err := application.Engine.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
