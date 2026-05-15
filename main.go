package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/s3"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/middleware"
)

//go:embed static
var staticFiles embed.FS

var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func main() {
	var exitCode int

	err := mainLogic()
	if err != nil {
		slog.Error("failed to start app", "error", err)
		exitCode = 1
	}
	defer func() { os.Exit(exitCode) }()
}

func mainLogic() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	conf, err := config.LoadConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: conf.GetSlogLevel(),
	}))

	logger.InfoContext(ctx, "starting gothreads", "version", version, "commit", commit, "host", conf.Server.Host, "port", conf.Server.Port)

	pool, err := db.NewPool(ctx, conf.DB.DSN(), logger)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer pool.Close()

	queries := db.New(pool)
	itemStore := store.NewItemStore(queries)
	userStore := store.NewUserStore(queries)

	s3Client, err := s3.NewS3Client(conf.S3, logger)
	if err != nil {
		return fmt.Errorf("failed to create S3 client: %w", err)
	}

	if err := s3Client.EnsureBucket(ctx); err != nil {
		logger.Warn("failed to ensure S3 bucket exists", slog.Any("error", err))
	}

	aiClient := ai.NewAIClient(conf.AI.BaseURL, conf.AI.VisionModel, conf.AI.TextModel, logger)
	rembgClient := ai.NewRembgClient(conf.Rembg.URL)

	itemService := service.NewItemService(logger, itemStore, s3Client, rembgClient, aiClient, aiClient)
	authService := service.NewAuthService(userStore)
	outfitService := service.NewOutfitService(logger, queries, itemStore, aiClient, aiClient)

	oidcProvider, err := oidc.NewProvider(ctx, conf.OAuth.IssuerURL)
	if err != nil {
		return fmt.Errorf("failed to discover OIDC provider: %w", err)
	}

	oidcConfig := &oidc.Config{
		ClientID: conf.OAuth.ClientID,
	}

	authHandler := handlers.NewAuthHandler(logger, authService, userStore, handlers.AuthConfig{
		ClientID:     conf.OAuth.ClientID,
		ClientSecret: conf.OAuth.ClientSecret,
		AuthorizeURL: oidcProvider.Endpoint().AuthURL,
		TokenURL:     oidcProvider.Endpoint().TokenURL,
		OIDCVerifier: oidcProvider.Verifier(oidcConfig),
	})

	authMiddleware := middleware.NewAuthMiddleware(middleware.AuthMiddlewareConfig{
		Logger:         logger,
		OIDCVerifier:   oidcProvider.Verifier(oidcConfig),
		UserLookup:     userStore,
		UserUpsert:     authService,
		TokenRefresher: authHandler,
	})

	httpHandlers := httptransport.Handlers{
		Auth:     authHandler,
		Item:     handlers.NewItemHandler(logger, itemService),
		Wardrobe: handlers.NewWardrobeHandler(logger, itemService, outfitService),
		Outfit:   handlers.NewOutfitHandler(logger, outfitService),
	}

	server := httptransport.NewServer(logger, httpHandlers, conf.Server, authMiddleware, s3Client, httptransport.BuildInfo{
		Version:     version,
		Commit:      commit,
		Date:        date,
		StaticFiles: staticFiles,
	})

	go func() {
		if err := server.Serve(ctx, nil); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("failed to serve server", "error", err)
		}
	}()

	terminateHandler(ctx, cancel, logger, server)

	return nil
}

func terminateHandler(
	ctx context.Context,
	cancel context.CancelFunc,
	logger *slog.Logger,
	srv *httptransport.Server,
) {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-sigCtx.Done()
	stop()
	logger.InfoContext(ctx, "received shutdown signal, starting graceful shutdown")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.ErrorContext(ctx, "unexpected error while shutting down server", slog.Any("error", err))
	} else {
		logger.InfoContext(ctx, "server shutdown completed successfully")
	}
}
