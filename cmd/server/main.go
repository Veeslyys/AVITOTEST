package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"syscall"

	"github.com/hozyain/avito-room-booking/internal/app"
	"github.com/hozyain/avito-room-booking/internal/config"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	application, err := app.New(ctx, cfg, "migrations")
	if err != nil {
		log.Fatalf("initialize app: %v", err)
	}
	defer application.Close()

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: application.Handler,
	}

	go func() {
		<-ctx.Done()
		_ = server.Shutdown(context.Background())
	}()

	log.Printf("server is listening on :%s", cfg.Port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("listen and serve: %v", err)
	}
}
