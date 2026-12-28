package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"gothreads/internal/config"
	"gothreads/internal/seed"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/s3"
)

func main() {
	if err := mainLogic(context.Background()); err != nil {
		slog.Error("failed to seed dataset", "error", err)
		os.Exit(1)
	}
}

func mainLogic(ctx context.Context) error {
	conf, err := config.LoadConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: conf.GetSlogLevel(),
	}))
	slog.SetDefault(logger)

	pool, err := db.NewPool(ctx, conf.DB.DSN(), logger)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer pool.Close()

	s3Client, err := s3.NewS3Client(conf.S3, logger)
	if err != nil {
		return fmt.Errorf("failed to create S3 client: %w", err)
	}
	if err := s3Client.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("failed to ensure S3 bucket exists: %w", err)
	}

	email := os.Getenv("SEED_EMAIL")
	if email == "" {
		email = "seed@example.com"
	}
	user, err := ensureUser(ctx, db.New(pool), email)
	if err != nil {
		return err
	}

	logger.InfoContext(ctx, "seeding dataset", "user_id", user.ID, "email", user.Email)
	if err := seed.Load(ctx, pool, s3Client, user.ID); err != nil {
		return fmt.Errorf("failed to load seed dataset: %w", err)
	}
	if err := seed.LoadInbox(ctx, seed.LoadInboxInput{Pool: pool, Photos: s3Client, UserID: user.ID}); err != nil {
		return fmt.Errorf("failed to load insight inbox seed: %w", err)
	}
	logger.InfoContext(ctx, "seeded dataset", "user_id", user.ID, "items", len(seed.Items), "outfits", len(seed.Outfits))
	if os.Getenv("SEED_YEAR") == "1" {
		today := time.Now()
		if err := seed.LoadYear(ctx, seed.LoadYearInput{Pool: pool, UserID: user.ID, Today: today}); err != nil {
			return fmt.Errorf("failed to load the seed year: %w", err)
		}
		if err := seed.LoadYearWeather(ctx, seed.LoadYearWeatherInput{Pool: pool, User: user, Today: today}); err != nil {
			return fmt.Errorf("failed to load the seed year's weather: %w", err)
		}
		logger.InfoContext(ctx, "seeded a year of wears", "user_id", user.ID, "trips", len(seed.Trips))
	}
	return nil
}

func ensureUser(ctx context.Context, queries *db.Queries, email string) (service.User, error) {
	users := store.NewUserStore(queries)
	user, err := users.GetUserByEmail(ctx, email)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, service.ErrNotFound) {
		return service.User{}, fmt.Errorf("failed to look up seed user %q: %w", email, err)
	}

	user, err = users.UpsertUser(ctx, email, "Seed User", fmt.Sprintf("seed:%s", email))
	if err != nil {
		return service.User{}, fmt.Errorf("failed to create seed user %q: %w", email, err)
	}
	return user, nil
}
