package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"

	"github.com/hozyain/avito-room-booking/internal/auth"
	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/config"
	"github.com/hozyain/avito-room-booking/internal/httpapi"
	"github.com/hozyain/avito-room-booking/internal/postgres"
	"github.com/hozyain/avito-room-booking/internal/service"
)

type Application struct {
	Handler http.Handler
	DB      *sql.DB
}

func New(ctx context.Context, cfg config.Config, migrationsDir string) (*Application, error) {
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}

	if err := postgres.RunMigrations(ctx, db, migrationsDir); err != nil {
		db.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	store := postgres.NewStore(db)
	clk := clock.RealClock{}
	jwtManager := auth.NewJWTManager(cfg.JWTSecret, cfg.JWTTTL)

	authService := service.NewAuthService(store, clk, jwtManager)
	roomService := service.NewRoomService(store, clk)
	bookingService := service.NewBookingService(store, clk, service.MockConferenceService{
		BaseURL: cfg.ConferenceBaseURL,
	})

	return &Application{
		Handler: httpapi.NewRouter(authService, roomService, bookingService, jwtManager, clk),
		DB:      db,
	}, nil
}

func (a *Application) Close() error {
	if a.DB == nil {
		return nil
	}

	return a.DB.Close()
}
