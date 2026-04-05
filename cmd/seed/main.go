package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/hozyain/avito-room-booking/internal/auth"
	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/config"
	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/hozyain/avito-room-booking/internal/postgres"
	"github.com/hozyain/avito-room-booking/internal/service"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	if err := postgres.RunMigrations(ctx, db, "migrations"); err != nil {
		log.Fatalf("run migrations: %v", err)
	}

	store := postgres.NewStore(db)
	clk := clock.RealClock{}
	authService := service.NewAuthService(store, clk, auth.NewJWTManager(cfg.JWTSecret, cfg.JWTTTL))
	roomService := service.NewRoomService(store, clk)

	if _, err := authService.DummyLogin(ctx, string(domain.RoleAdmin)); err != nil {
		log.Fatalf("ensure dummy admin: %v", err)
	}

	if _, err := authService.DummyLogin(ctx, string(domain.RoleUser)); err != nil {
		log.Fatalf("ensure dummy user: %v", err)
	}

	rooms, err := store.ListRooms(ctx)
	if err != nil {
		log.Fatalf("list rooms: %v", err)
	}

	if len(rooms) > 0 {
		log.Printf("seed skipped: %d room(s) already exist", len(rooms))
		return
	}

	admin := domain.AuthClaims{
		UserID: service.DummyAdminID,
		Role:   domain.RoleAdmin,
	}

	execRoomDescription := "Large room with TV and whiteboard"
	execRoomCapacity := 12
	execRoom, err := roomService.CreateRoom(ctx, admin, "Executive board room", &execRoomDescription, &execRoomCapacity)
	if err != nil {
		log.Fatalf("create first room: %v", err)
	}

	focusRoomDescription := "Compact room for quick syncs"
	focusRoomCapacity := 4
	focusRoom, err := roomService.CreateRoom(ctx, admin, "Focus room", &focusRoomDescription, &focusRoomCapacity)
	if err != nil {
		log.Fatalf("create second room: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, execRoom.ID, []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}, 9*60, 18*60); err != nil {
		log.Fatalf("create first schedule: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, focusRoom.ID, []time.Weekday{time.Monday, time.Wednesday, time.Friday}, 10*60, 17*60); err != nil {
		log.Fatalf("create second schedule: %v", err)
	}

	log.Printf("seed completed successfully")
}
