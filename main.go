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
	"sync"
	"syscall"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/riverqueue/rivercontrib/otelriver"

	"gothreads/internal/config"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/ogcard"
	"gothreads/internal/service/productpage"
	"gothreads/internal/service/visual"
	"gothreads/internal/service/weather"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/queue"
	"gothreads/internal/store/s3"
	"gothreads/internal/telemetry"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/middleware"
	transport_mcp "gothreads/internal/transport/mcp"
	transport_sse "gothreads/internal/transport/sse"
	"gothreads/internal/webbotauth"
)

//go:embed static
var staticFiles embed.FS

const (
	photoLightInterval  = 10 * time.Minute
	photoColourInterval = 10 * time.Minute
	lowestJobPriority   = 4
)

var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "gen-key":
			if err := genKeyCmd(os.Args[2:]); err != nil {
				slog.Error("failed to generate key", "error", err)
				os.Exit(1)
			}
			return
		case "sign-challenge":
			if err := signChallengeCmd(os.Args[2:]); err != nil {
				slog.Error("failed to sign challenge", "error", err)
				os.Exit(1)
			}
			return
		}
	}

	var exitCode int

	err := mainLogic()
	if err != nil {
		slog.Error("failed to start app", "error", err)
		exitCode = 1
	}
	defer func() { os.Exit(exitCode) }()
}

func genKeyCmd(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: gothreads gen-key <path>")
	}
	keyPEM, err := webbotauth.GenerateKeyPEM()
	if err != nil {
		return err
	}
	if err := os.WriteFile(args[0], keyPEM, 0o600); err != nil {
		return fmt.Errorf("failed to write web bot auth key %s: %w", args[0], err)
	}
	return nil
}

func signChallengeCmd(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: gothreads sign-challenge <challenge>")
	}
	keyPath := os.Getenv("GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH")
	if keyPath == "" {
		return fmt.Errorf("GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH is not set")
	}
	signer, err := webbotauth.Load(keyPath, "")
	if err != nil {
		return fmt.Errorf("failed to load web bot auth key: %w", err)
	}
	fmt.Println(signer.SignChallenge(args[0]))
	return nil
}

func mainLogic() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	conf, err := config.LoadConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	logger, stopLogs, err := telemetry.NewLogger(ctx, telemetry.LoggerInput{
		Output: os.Stdout, Level: conf.GetSlogLevel(), Endpoint: conf.Otel.LogsEndpoint, Version: version,
	})
	if err != nil {
		return fmt.Errorf("failed to set up logging: %w", err)
	}
	defer func() {
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer flushCancel()
		if err := stopLogs(flushCtx); err != nil {
			logger.WarnContext(flushCtx, "failed to flush logs", slog.Any("error", err))
		}
	}()

	logger.InfoContext(ctx, "starting gothreads", "version", version, "commit", commit, "host", conf.Server.Host, "port", conf.Server.Port)

	pool, err := db.NewPool(ctx, conf.DB.DSN(), logger)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer pool.Close()

	meters, stopMetrics, err := telemetry.Setup(ctx, telemetry.SetupInput{Endpoint: conf.Otel.Endpoint, Interval: conf.Otel.Interval, Version: version})
	if err != nil {
		return fmt.Errorf("failed to set up metrics: %w", err)
	}
	defer func() {
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer flushCancel()
		if err := stopMetrics(flushCtx); err != nil {
			logger.WarnContext(flushCtx, "failed to flush metrics", slog.Any("error", err))
		}
	}()
	riverStats := store.NewRiverStats(pool)
	if err := telemetry.RegisterRiverBacklog(meters, riverStats, logger); err != nil {
		return fmt.Errorf("failed to register river metrics: %w", err)
	}
	if err := telemetry.RegisterPoolStats(meters, pool); err != nil {
		return fmt.Errorf("failed to register pool metrics: %w", err)
	}
	aiMetrics, err := telemetry.NewAIMetrics(meters)
	if err != nil {
		return fmt.Errorf("failed to create ai metrics: %w", err)
	}
	httpMetrics, err := telemetry.NewHTTPMetrics(meters)
	if err != nil {
		return fmt.Errorf("failed to create http metrics: %w", err)
	}
	weatherHistoryMetrics, err := telemetry.NewWeatherHistoryMetrics(meters)
	if err != nil {
		return fmt.Errorf("failed to create weather history metrics: %w", err)
	}

	uploadReconciler, err := service.NewUploadReconciler(service.NewUploadReconcilerInput{
		Store: store.NewUploadReconcileStore(pool), Logger: logger, Meter: meters.Meter("gothreads"),
	})
	if err != nil {
		return fmt.Errorf("failed to create upload reconciler: %w", err)
	}

	queries := db.New(pool)
	itemTransactions := store.NewItemTransactions(pool)
	itemUploadStore := store.NewItemUploadStore(queries)
	userStore := store.NewUserStore(queries)
	wearStore := store.NewWearStore(pool)
	occasionService := service.NewOccasionService(store.NewOccasionStore(pool))
	colourOverrideService := service.NewColourOverrideService(store.NewColourOverrideStore(pool))
	insightStateService := service.NewInsightStateService(store.NewInsightStateStore(pool))
	shareStore := store.NewShareStore(queries)
	settingsStore := store.NewSettingsStore(queries)

	s3Client, err := s3.NewS3Client(conf.S3, logger)
	if err != nil {
		return fmt.Errorf("failed to create S3 client: %w", err)
	}

	if err := s3Client.EnsureBucket(ctx); err != nil {
		logger.Warn("failed to ensure S3 bucket exists", slog.Any("error", err))
	}

	uploadObjectStore := store.NewUploadObjectStore(pool)
	uploadObjectCleaner, err := service.NewUploadObjectCleaner(service.NewUploadObjectCleanerInput{
		Store: uploadObjectStore, Objects: s3Client, Logger: logger, Meter: meters.Meter("gothreads"),
	})
	if err != nil {
		return fmt.Errorf("failed to create upload object cleaner: %w", err)
	}
	orphanSweep, err := service.NewOrphanSweep(service.NewOrphanSweepInput{
		Store: uploadObjectStore, Objects: s3Client, Logger: logger, Meter: meters.Meter("gothreads"), Delete: conf.App.OrphanSweepDelete,
	})
	if err != nil {
		return fmt.Errorf("failed to create orphan photo sweep: %w", err)
	}

	aiClient := ai.NewInstrumentedAIClient(ai.NewAIClientInput{
		BaseURL: conf.AI.BaseURL, APIKey: conf.AI.APIKey, VisionModel: conf.AI.VisionModel, TextModel: conf.AI.TextModel, Logger: logger, Calls: aiMetrics,
	})
	rembgClient := ai.NewRembgClient(conf.Rembg.URL, conf.Rembg.Model)

	queueStore, err := queue.New(pool)
	if err != nil {
		return fmt.Errorf("failed to create queue store: %w", err)
	}
	handler := jobs.NewJobHandler()
	itemJobEnqueuer := jobprocessors.NewJobEnqueuer(pool, queueStore)
	ogCards, err := newOGCardService(logger, s3Client)
	if err != nil {
		return err
	}

	calendarService := service.NewCalendarService(wearStore).WithPhotoStorage(s3Client)

	itemService := service.NewItemService(service.NewItemServiceInput{
		Logger:       logger,
		Queries:      queries,
		Transactions: itemTransactions,
		Uploads:      itemUploadStore,
		Images: service.ItemImagePipeline{
			Storage:           s3Client,
			BackgroundRemover: rembgClient,
		},
		AI: service.ItemAI{
			Analyzer:  aiClient,
			Matcher:   aiClient,
			Care:      aiClient,
			Swatches:  aiClient,
			Formality: aiClient,
			Patterns:  aiClient,
		},
		Jobs:    itemJobEnqueuer,
		Objects: uploadObjectStore,
	}).WithOutfits(store.NewOutfitItemAppender(queries)).WithBulk(store.NewItemBulkStore(queries)).WithOGCards(ogCards)
	calendarService.WithItems(itemService)

	var webBotSigner *webbotauth.Signer
	var webBotDirectory []byte
	if conf.ProductPage.WebBotKeyPath != "" || conf.ProductPage.WebBotDirectoryURL != "" {
		if conf.ProductPage.WebBotKeyPath == "" || conf.ProductPage.WebBotDirectoryURL == "" {
			return fmt.Errorf("expected both GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH and GOTHREADS_PRODUCT_PAGE_WEB_BOT_DIRECTORY_URL to be set")
		}
		if _, err := os.Stat(conf.ProductPage.WebBotKeyPath); errors.Is(err, os.ErrNotExist) {
			keyPEM, genErr := webbotauth.GenerateKeyPEM()
			if genErr != nil {
				return fmt.Errorf("failed to generate web bot auth key: %w", genErr)
			}
			if writeErr := os.WriteFile(conf.ProductPage.WebBotKeyPath, keyPEM, 0o600); writeErr != nil {
				return fmt.Errorf("failed to write web bot auth key %s: %w", conf.ProductPage.WebBotKeyPath, writeErr)
			}
			logger.WarnContext(ctx, "generated new web bot auth key", "path", conf.ProductPage.WebBotKeyPath)
		} else if err != nil {
			return fmt.Errorf("failed to read web bot auth key %s: %w", conf.ProductPage.WebBotKeyPath, err)
		}
		signer, err := webbotauth.Load(conf.ProductPage.WebBotKeyPath, conf.ProductPage.WebBotDirectoryURL)
		if err != nil {
			return fmt.Errorf("failed to load web bot auth signer: %w", err)
		}
		directory, err := signer.Directory()
		if err != nil {
			return fmt.Errorf("failed to build web bot auth directory: %w", err)
		}
		webBotSigner = signer
		webBotDirectory = directory
		logger.InfoContext(ctx, "web bot auth enabled", "key_id", signer.KeyID())
	}

	productPageClient := productpage.NewClient(productpage.NewClientInput{
		Timeout:      conf.ProductPage.Timeout,
		AllowPrivate: conf.ProductPage.AllowPrivate,
		CareBrowser:  productpage.CareBrowserConfig{Chromium: conf.ProductPage.CareChromium, Bwrap: conf.ProductPage.CareBwrap},
		Signer:       webBotSigner,
	})
	sizesStore := store.NewSizesStore(pool)
	productImportService := service.NewProductImportService(service.NewProductImportServiceInput{
		Logger:       logger,
		Scraper:      productPageClient,
		Extractor:    aiClient,
		Photos:       s3Client,
		Materials:    queries,
		Transactions: itemTransactions,
		Jobs:         itemUploadStore,
		Dispatcher:   itemJobEnqueuer,
		Outfits:      store.NewOutfitItemAppender(queries),
		MySizes:      sizesStore,
		Objects:      uploadObjectStore,
	})
	wishlistStore := store.NewWishlistStore(pool)
	wishlistService := service.NewWishlistService(service.NewWishlistServiceInput{Store: wishlistStore, Reader: productPageClient, Images: productPageClient, MySizes: sizesStore, Logger: logger})
	authService := service.NewAuthService(userStore)
	shareService := service.NewShareService(shareStore).WithOGCards(ogCards, logger)
	weatherClient := weather.NewClient(weather.NewClientInput{
		GeocodingURL: conf.Weather.GeocodingURL,
		ForecastURL:  conf.Weather.ForecastURL,
		CacheTTL:     conf.Weather.CacheTTL,
	})
	settingsService := service.NewSettingsService(settingsStore, weatherClient)
	weatherService := service.NewWeatherService(logger, settingsStore, weatherClient)
	tasteStore := store.NewTasteStore(pool)
	tasteProfileService := service.NewTasteProfileService(service.TasteProfileServiceInput{
		Store: tasteStore, Summarizer: aiClient, Jobs: itemUploadStore, Dispatcher: itemJobEnqueuer, Logger: logger,
	})
	outfitService := service.NewOutfitService(logger, queries, itemService, aiClient, aiClient, itemUploadStore, itemJobEnqueuer).
		WithDraftWriter(store.NewOutfitDraftWriter(pool)).
		WithEditor(store.NewOutfitEditStore(pool)).
		WithWeather(weatherService).
		WithPhotoStorage(s3Client).
		WithNamer(aiClient).
		WithMinFit(settingsService).
		WithColourOverrides(store.NewColourOverrideStore(pool)).
		WithOGCards(ogCards).
		WithTaste(tasteProfileService)

	collectionService := service.NewCollectionService(service.NewCollectionServiceInput{
		Store: store.NewCollectionStore(pool), Items: itemService, Outfits: outfitService,
		Formula: service.NewOutfitFormulaService(settingsStore, store.NewColourOverrideStore(pool)),
	})
	repairService := service.NewRepairService(service.NewRepairServiceInput{Logger: logger, Store: store.NewRepairStore(pool), Images: s3Client})

	handler.Register(service.ItemAnalyzeUploadJobKind, &jobprocessors.AnalyzeUpload{Svc: itemService})
	handler.Register(service.ItemPhotoJobKind, &jobprocessors.ItemPhoto{Svc: itemService})
	handler.Register(service.ItemImportLinkJobKind, &jobprocessors.ImportLink{Svc: productImportService})
	handler.Register(service.OutfitSuggestJobKind, &jobprocessors.OutfitSuggest{Svc: outfitService})
	handler.Register(service.OutfitRateJobKind, &jobprocessors.OutfitRate{Svc: outfitService})
	tripStore := store.NewTripStore(pool)
	tripService := service.NewTripService(tripStore).WithWash(tripStore).WithDrafts(itemUploadStore, itemJobEnqueuer, aiClient).WithGeocoder(logger, weatherClient).WithMinFit(settingsService).
		WithVisualReview(service.TripVisualReview{Reviewer: aiClient, Photos: s3Client}).WithTaste(tasteProfileService)
	handler.Register(service.TripSuggestJobKind, &jobprocessors.TripSuggest{Svc: tripService})
	recordedWeather := service.NewRecordedWeatherWithColdWear(store.NewDayWeatherStore(pool))
	insightsService := service.NewInsightsService(service.NewInsightsServiceInput{
		Store: wearStore, Items: itemService, Archived: itemService, Outfits: outfitService, Repairs: repairService, Costs: itemService,
		Trips: tripService, Calendar: wearStore, States: insightStateService, Weather: weatherService,
		History: recordedWeather, Settings: settingsService, Logger: logger,
	})
	analysisService := service.NewWardrobeAnalysisService(service.WardrobeAnalysisServiceInput{
		Items:      itemService,
		Analyzer:   aiClient,
		Jobs:       itemUploadStore,
		Dispatcher: itemJobEnqueuer,
	})
	handler.Register(service.WardrobeAnalyzeJobKind, &jobprocessors.WardrobeAnalyze{Svc: analysisService})
	formalityService := service.NewFormalityBackfillService(service.FormalityBackfillServiceInput{
		Logger:     logger,
		Items:      store.NewFormalityStore(pool),
		Suggester:  aiClient,
		Jobs:       itemUploadStore,
		Dispatcher: itemJobEnqueuer,
	})
	handler.Register(service.FormalityBackfillJobKind, &jobprocessors.FormalityBackfill{Svc: formalityService})
	sizesService := service.NewSizesService(service.NewSizesServiceInput{Store: sizesStore, Settings: settingsStore})
	gapsService := service.NewOutfitGapsService(service.OutfitGapsServiceInput{
		Items:       itemService,
		Collections: collectionService,
		Formula:     service.NewOutfitFormulaService(settingsStore, store.NewColourOverrideStore(pool)),
		Wishlist:    wishlistStore,
		Ranker:      aiClient,
		Jobs:        itemUploadStore,
		Dispatcher:  itemJobEnqueuer,
		Taste:       tasteProfileService,
	})
	handler.Register(service.OutfitGapsRankJobKind, &jobprocessors.OutfitGapsRank{Svc: gapsService})
	stylistService := service.NewStylistService(service.StylistServiceInput{
		Items:    itemService,
		Calendar: calendarService,
		Weather:  weatherService,
		Wishlist: wishlistStore,
		Gaps:     gapsService,
		Styler:   aiClient,
		Store:    store.NewStylistStore(db.New(pool)),
		Taste:    tasteProfileService,
	})
	buyCheckService := service.NewBuyCheckService(service.BuyCheckServiceInput{
		Photos:        s3Client,
		ProductImages: productPageClient,
		LinkPreviews:  wishlistStore,
		Wishlist:      wishlistService,
		Chart:         productPageClient,
		Items:         itemService,
		Costs:         itemService,
		Sizes:         sizesService,
		AI:            aiClient,
		Jobs:          itemUploadStore,
		Dispatcher:    itemJobEnqueuer,
		Outfits:       gapsService,
	})
	handler.Register(service.BuyCheckJobKind, &jobprocessors.BuyCheck{Svc: buyCheckService})
	wantFitService := service.NewWantFitService(service.WantFitServiceInput{
		Items:      itemService,
		Analyzer:   aiClient,
		Wants:      wishlistStore,
		Jobs:       itemUploadStore,
		Dispatcher: itemJobEnqueuer,
	})
	handler.Register(service.WantFitJobKind, &jobprocessors.WantFit{Svc: wantFitService})
	fitService := service.NewFitService(service.FitServiceInput{
		Logger:     logger,
		Store:      store.NewFitStore(pool),
		Items:      itemService,
		Images:     s3Client,
		Scraper:    productPageClient,
		Analyzer:   aiClient,
		Jobs:       itemUploadStore,
		Dispatcher: itemJobEnqueuer,
	})
	handler.Register(service.ItemFitJobKind, &jobprocessors.ItemFit{Svc: fitService})
	handler.Register(service.FitRulesJobKind, &jobprocessors.FitRules{Svc: fitService})
	accountService := service.NewAccountService(store.NewAccountStore(pool, queueStore), s3Client)
	handler.Register(service.AccountPurgeStorageJobKind, &jobprocessors.AccountPurgeStorage{Logger: logger, Svc: accountService})
	handler.Register(service.AccountPurgeKeysJobKind, &jobprocessors.AccountPurgeKeys{Logger: logger, Svc: accountService})
	importStore := store.NewImportStore(pool, queueStore)
	exportService := service.NewExportService(store.NewExportStore(pool))
	importService := service.NewImportService(service.NewImportServiceInput{Logger: logger, Store: importStore, Objects: s3Client, Exporter: exportService})
	handler.Register(service.ImportJobKind, &jobprocessors.AccountImport{Svc: importService})
	weatherHistoryStore := store.NewWeatherHistoryStore(pool)
	weatherHistoryService := service.NewWeatherHistoryService(service.NewWeatherHistoryServiceInput{
		Logger: logger, Store: weatherHistoryStore, Recorder: weatherHistoryMetrics,
		Provider: weather.NewHistoryClient(weather.HistoryClientInput{
			ForecastURL: conf.Weather.ForecastURL, ArchiveURL: conf.Weather.ArchiveURL, APIKey: conf.Weather.APIKey,
		}),
		Config: service.WeatherHistoryConfig{
			Enabled: conf.Weather.HistoryEnabled, MinInterval: conf.Weather.HistoryMinInterval, DailyLimit: conf.Weather.HistoryDailyLimit,
			Secret: []byte(conf.Weather.HistorySecret),
		},
	})
	weatherHistorySweep := &jobprocessors.WeatherHistorySweep{Svc: weatherHistoryService, Users: weatherHistoryStore, Queue: queueStore, Logger: logger}
	handler.Register(service.WeatherHistoryUserJobKind, &jobprocessors.WeatherHistoryUser{Svc: weatherHistoryService, Queue: queueStore, Logger: logger})
	handler.Register(service.WeatherHistoryFetchJobKind, &jobprocessors.WeatherHistoryFetch{Svc: weatherHistoryService, Logger: logger})
	importCleaner := service.NewImportCleaner(service.NewImportCleanerInput{Store: importStore, Objects: s3Client, Logger: logger})

	idempotencyService := service.NewIdempotencyService(store.NewIdempotencyStore(pool))
	tasteService := service.NewTasteService(tasteStore, logger)
	handler.Register(jobprocessors.TasteProfileRefreshUserKind, &jobprocessors.TasteProfileRefresh{Svc: tasteProfileService, Logger: logger})
	handler.Register(service.TasteProfileRefreshJobKind, &jobprocessors.TasteRefreshNow{Svc: tasteProfileService})
	var tasteRefresh jobs.JobProcessor = &jobprocessors.Noop{Kind: jobprocessors.TasteProfileRefreshKind, Logger: logger}
	if conf.AI.Enabled() {
		tasteRefresh = jobprocessors.NewTasteProfileFanOut(jobprocessors.TasteProfileFanOutInput{Users: userStore, Queue: queueStore, Logger: logger})
	}

	photoLight := service.NewPhotoLightBackfill(service.NewPhotoLightBackfillInput{Logger: logger, Store: store.NewPhotoLightStore(pool), Photos: s3Client})
	photoColour := service.NewPhotoColourBackfill(service.NewPhotoColourBackfillInput{Logger: logger, Store: store.NewPhotoColourStore(pool), Photos: s3Client})
	workerConfig := jobs.WorkerConfig{
		Plugins:     []rivertype.Plugin{otelriver.NewMiddleware(&otelriver.MiddlewareConfig{MeterProvider: meters, EnableSemanticMetrics: true})},
		Timeouts:    map[string]time.Duration{service.ImportJobKind: service.ImportJobTimeout},
		Retries:     map[string][]time.Duration{service.WeatherHistoryFetchJobKind: jobprocessors.WeatherFetchRetries},
		ExtraQueues: map[string]int{service.WeatherHistoryQueue: 1},
		Periodic: []jobs.Periodic{
			{
				Name:      jobprocessors.TasteProfileRefreshKind,
				Schedule:  jobs.Daily(3, 30),
				Processor: tasteRefresh,
			},
			{
				Name:      jobprocessors.TasteSignalPruneKind,
				Schedule:  jobs.Daily(3, 15),
				Processor: &jobprocessors.TasteSignalPrune{Svc: tasteService, Logger: logger},
			},
			{
				Name:      jobprocessors.IdempotencyKeyPruneKind,
				Schedule:  jobs.Daily(3, 45),
				Processor: &jobprocessors.IdempotencyKeyPrune{Svc: idempotencyService, Logger: logger},
			},
			{
				Name:        jobprocessors.OrphanPhotoSweepKind,
				Schedule:    jobs.Daily(4, 15),
				Processor:   &jobprocessors.OrphanPhotoSweep{Svc: orphanSweep},
				MaxAttempts: 2,
				Priority:    lowestJobPriority,
			},
			{
				Name:        service.WeatherHistorySweepJobKind,
				Schedule:    jobs.Daily(14, 30),
				Processor:   weatherHistorySweep,
				MaxAttempts: jobprocessors.WeatherPlanAttempts,
			},
			{
				Name:      jobprocessors.PhotoLightBackfillKind,
				Schedule:  jobs.Every(photoLightInterval),
				Processor: &jobprocessors.PhotoLightBackfill{Svc: photoLight, Logger: logger},
				Priority:  lowestJobPriority,
			},
			{
				Name:      jobprocessors.PhotoColourBackfillKind,
				Schedule:  jobs.Every(photoColourInterval),
				Processor: &jobprocessors.PhotoColourBackfill{Svc: photoColour, Logger: logger},
				Priority:  lowestJobPriority,
			},
		},
	}
	var visualService *visual.Service
	var embedSweeper *visual.Sweeper
	if conf.Embed.Enabled() {
		embedKey := visual.ModelKey{Model: conf.Embed.Model, Dims: conf.Embed.Dims}
		embedStore := store.NewEmbeddingStore(pool)
		visualService = visual.NewService(visual.NewServiceInput{
			Logger:     logger,
			Embedder:   ai.NewEmbedClient(ai.NewEmbedClientInput{BaseURL: conf.Embed.BaseURL, Model: conf.Embed.Model, Dims: conf.Embed.Dims}),
			Store:      embedStore,
			Items:      itemService,
			Photos:     s3Client,
			BgRemover:  rembgClient,
			Enqueuer:   itemJobEnqueuer,
			Dismissals: store.NewDismissalStore(queries),
			Key:        embedKey,
		})
		itemService.WithEmbeds(itemJobEnqueuer).WithLookAlikes(visualService)
		productImportService.WithEmbeds(itemJobEnqueuer)
		importService.WithEmbeds(itemJobEnqueuer)
		buyCheckService.WithLookAlikes(visualService)
		handler.Register(service.ItemEmbedJobKind, &jobprocessors.EmbedItem{Svc: visualService, Jobs: itemUploadStore})
		workerConfig.ExtraQueues[jobprocessors.EmbedQueue] = 1
		embedSweeper = visual.NewSweeper(visual.NewSweeperInput{Store: embedStore, Enqueuer: itemJobEnqueuer, Logger: logger, Key: embedKey})
		logger.InfoContext(ctx, "visual search enabled", "model", conf.Embed.Model, "dims", conf.Embed.Dims)
	}

	workerClient, err := jobs.NewWorkerClient(pool, handler, workerConfig)
	if err != nil {
		return fmt.Errorf("failed to create worker client: %w", err)
	}

	oidcProvider, err := oidc.NewProvider(ctx, conf.OAuth.IssuerURL)
	if err != nil {
		return fmt.Errorf("failed to discover OIDC provider: %w", err)
	}

	var providerClaims struct {
		EndSessionEndpoint string `json:"end_session_endpoint"`
	}
	if err := oidcProvider.Claims(&providerClaims); err != nil {
		return fmt.Errorf("failed to read OIDC provider metadata: %w", err)
	}

	oidcConfig := &oidc.Config{
		ClientID: conf.OAuth.ClientID,
	}

	authHandler := handlers.NewAuthHandler(logger, authService, handlers.AuthConfig{
		ClientID:      conf.OAuth.ClientID,
		ClientSecret:  conf.OAuth.ClientSecret,
		AuthorizeURL:  oidcProvider.Endpoint().AuthURL,
		TokenURL:      oidcProvider.Endpoint().TokenURL,
		EndSessionURL: providerClaims.EndSessionEndpoint,
		Provider:      conf.OAuth.Provider,
		OIDCVerifier:  oidcProvider.Verifier(oidcConfig),
	})

	authMiddleware := middleware.NewAuthMiddleware(middleware.AuthMiddlewareConfig{
		Logger:         logger,
		OIDCVerifier:   oidcProvider.Verifier(oidcConfig),
		UserLookup:     authService,
		UserUpsert:     authService,
		TokenRefresher: authHandler,
	})

	wearService := service.NewWearService(wearStore).WithItems(itemService).WithRepairs(repairService).WithWeather(recordedWeather, settingsService)
	httpHandlers := httptransport.Handlers{
		AIOff:          !conf.AI.Enabled(),
		AIJobCanceller: store.NewAIJobCancellation(pool, queueStore),
		Health: handlers.NewHealthHandler(handlers.NewHealthHandlerInput{
			Logger: logger, DB: pool, Backlog: riverStats, Build: handlers.HealthBuild{Version: version, Commit: commit, Date: date},
		}),
		RequestMetrics: httpMetrics,
		Timezone:       middleware.NewTimezoneMiddleware(logger, settingsStore),
		Auth:           authHandler,
		Item:           handlers.NewItemHandler(logger, itemService).WithOutfits(outfitService).WithWears(wearService).WithRepairs(repairService).WithWants(wishlistStore).WithFit(fitService).WithRatingActivity(itemUploadStore),
		Fit:            handlers.NewFitHandler(handlers.NewFitHandlerInput{Logger: logger, Service: fitService, Items: itemService, Validate: httptransport.NewRequestValidator()}),
		ItemBulk: handlers.NewItemBulkHandler(handlers.NewItemBulkHandlerInput{
			Logger: logger, Service: itemService, Insights: insightStateService, Validate: httptransport.NewRequestValidator(),
		}),
		Wardrobe: handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
			Logger:      logger,
			Service:     itemService,
			Outfits:     outfitService,
			Calendar:    calendarService,
			LastWorn:    wearStore,
			Weather:     weatherService,
			Trips:       tripService,
			Formality:   formalityService,
			Repairs:     repairService,
			Collections: collectionService,
		}),
		Search: handlers.NewSearchHandler(handlers.NewSearchHandlerInput{
			Logger: logger, Items: itemService, Outfits: outfitService,
		}),
		Wishlist: handlers.NewWishlistHandler(handlers.NewWishlistHandlerInput{
			Logger: logger, Store: wishlistStore, Wishlist: wishlistService, BuyCheck: buyCheckService, Items: itemService,
			Outfits: gapsService, Validate: httptransport.NewRequestValidator(),
		}),
		Sizes: handlers.NewSizesHandler(handlers.NewSizesHandlerInput{
			Logger:   logger,
			Sizes:    sizesService,
			Units:    settingsService,
			Validate: httptransport.NewRequestValidator(),
		}),
		Taste: handlers.NewTasteHandler(handlers.NewTasteHandlerInput{
			Logger: logger, Taste: tasteProfileService, Validate: httptransport.NewRequestValidator(),
		}),
		Trip: handlers.NewTripHandler(handlers.NewTripHandlerInput{
			Logger:   logger,
			Trips:    tripService,
			Wardrobe: outfitService,
			Weather:  weatherService,
			Outfits:  outfitService,
			Washer:   itemService,
			Validate: httptransport.NewRequestValidator(),
		}),
		Outfit: handlers.NewOutfitHandler(logger, outfitService).
			WithItemSources(handlers.BuilderItemSources{Imports: productImportService, Uploads: itemService}).
			WithWeather(weatherService).
			WithPlanner(calendarService).
			WithValidator(httptransport.NewRequestValidator()).
			WithLastWorn(wearStore).
			WithShares(shareService).
			WithCollections(collectionService).
			WithTaste(tasteService),
		Wear: handlers.NewWearHandler(logger, wearService),
		Calendar: handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
			Logger:      logger,
			Trips:       tripService,
			Calendar:    calendarService,
			Outfits:     outfitService,
			Weather:     weatherService,
			Occasions:   occasionService,
			Items:       itemService,
			LastWorn:    wearStore,
			Repairs:     repairService,
			Collections: collectionService,
			Taste:       tasteService,
			Validate:    httptransport.NewRequestValidator(),
		}),
		Quick: handlers.NewQuickHandler(handlers.NewQuickHandlerInput{
			Logger:   logger,
			Calendar: calendarService,
			Outfits:  outfitService,
			Weather:  weatherService,
			Validate: httptransport.NewRequestValidator(),
		}),
		Sharing: handlers.NewSharingHandler(logger, shareService, httptransport.NewRequestValidator()),
		Nav: handlers.NewNavHandler(handlers.NewNavHandlerInput{
			Logger: logger, Items: itemService, Repairs: repairService, Trips: tripService,
			Wants: wishlistStore, Insights: insightsService, Shares: shareService,
		}),
		Occasion:       handlers.NewOccasionHandler(logger, occasionService, httptransport.NewRequestValidator()),
		ColourOverride: handlers.NewColourOverrideHandler(logger, colourOverrideService, httptransport.NewRequestValidator()),
		Settings: handlers.NewSettingsHandler(handlers.NewSettingsHandlerInput{
			Logger:    logger,
			Settings:  settingsService,
			Exporter:  exportService,
			Images:    s3Client,
			Deleter:   accountService,
			Sessions:  authHandler,
			Shares:    shareService,
			Occasions: occasionService,
			Colours:   colourOverrideService,
			Imports:   importService,
		}),
		Weather:       handlers.NewWeatherHandler(logger, weatherService),
		ProductPage:   handlers.NewProductPageHandler(handlers.NewProductPageHandlerInput{Logger: logger, Scraper: productPageClient, MySizes: sizesStore}),
		ProductImport: handlers.NewProductImportHandler(logger, productImportService),
		Shared: handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
			Logger: logger, Resolver: shareService, Outfits: outfitService, Collections: collectionService, Items: itemService,
			OGCards: ogCards, PublicBaseURL: conf.App.PublicBaseURL,
		}),
		SSEItem:   transport_sse.NewItemHandler(logger, itemService),
		SSEOutfit: transport_sse.NewOutfitHandler(logger, outfitService),
		WardrobeAnalysis: handlers.NewWardrobeAnalysisHandler(handlers.NewWardrobeAnalysisHandlerInput{
			Logger:  logger,
			Service: analysisService,
		}),
		Insights: handlers.NewInsightsHandler(handlers.NewInsightsHandlerInput{
			Logger: logger, Insights: insightsService, Inbox: insightsService, States: insightStateService,
			Analysis: analysisService, Occasions: occasionService,
		}),
		OutfitGaps: handlers.NewOutfitGapsHandler(handlers.NewOutfitGapsHandlerInput{
			Logger: logger, Gaps: gapsService, AI: aiClient, Validate: httptransport.NewRequestValidator(),
		}),
		SSEWardrobeAnalysis: transport_sse.NewWardrobeAnalysisHandler(logger, analysisService),
		Formality: handlers.NewFormalityHandler(handlers.NewFormalityHandlerInput{
			Logger: logger, Service: formalityService, Validate: httptransport.NewRequestValidator(),
		}),
		SSEFormality: transport_sse.NewFormalityBackfillHandler(logger, formalityService),
		Stylist: handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
			Logger: logger, Service: stylistService, Items: itemService, Outfits: outfitService, Calendar: calendarService,
			Weather: weatherService, LastWorn: wearStore, Taste: tasteService, Validate: httptransport.NewRequestValidator(),
		}),
		SSEStylist: transport_sse.NewStylistStreamHandler(logger, stylistService, itemService),
		Repair: handlers.NewRepairHandler(handlers.NewRepairHandlerInput{
			Logger: logger, Repairs: repairService, Items: itemService, Insights: insightStateService, Validate: httptransport.NewRequestValidator(),
		}),
		Cleanout: handlers.NewCleanoutHandler(handlers.NewCleanoutHandlerInput{
			Logger:   logger,
			Service:  service.NewCleanoutService(service.NewCleanoutServiceInput{Store: store.NewCleanoutStore(pool), Items: itemService, Wears: wearStore, Archiver: itemService}),
			Validate: httptransport.NewRequestValidator(),
		}),
		Collection: handlers.NewCollectionHandler(handlers.NewCollectionHandlerInput{
			Logger: logger, Collections: collectionService, Items: itemService, Validate: httptransport.NewRequestValidator(),
		}),
		Visual: newVisualHandler(logger, visualService, itemService),
		Import: handlers.NewImportHandler(handlers.NewImportHandlerInput{
			Logger: logger, Imports: importService, Validate: httptransport.NewRequestValidator(), MaxBytes: conf.Import.MaxBytes,
		}),
		SSEImport: transport_sse.NewImportHandler(logger, importService),
	}
	if visualService != nil {
		httpHandlers.Settings.WithVisual(visualService)
	}

	if conf.MCP.Enabled {
		mcpHandler, err := newMCPHandler(newMCPHandlerInput{
			Logger: logger, Conf: conf, Provider: oidcProvider, Users: authService,
			Items: itemService, Outfits: outfitService, Calendar: calendarService, Occasions: occasionService,
			Wear: wearService, WishlistReader: wishlistStore, WishlistWriter: wishlistService,
			Weather: weatherService, Repairs: repairService, Colours: colourOverrideService, Collections: collectionService, Gaps: gapsService, Insights: insightsService, Taste: tasteProfileService, Trips: tripService, Visual: visualService,
			Imports: importService, ProductImports: productImportService, Timezones: settingsStore, Images: productPageClient,
		})
		if err != nil {
			return err
		}
		httpHandlers.MCP = &mcpHandler
		logger.InfoContext(ctx, "mcp server enabled", "resource", conf.MCP.ResourceURL)
	}

	server := httptransport.NewServer(logger, httpHandlers, conf.Server, authMiddleware, s3Client, httptransport.BuildInfo{
		Version:     version,
		Commit:      commit,
		Date:        date,
		StaticFiles: staticFiles,
	}, webBotDirectory, webBotSigner)

	go func() {
		if err := workerClient.Start(ctx); err != nil {
			logger.Error("failed to start worker client", "error", err)
		}
	}()
	if _, err := queueStore.Enqueue(ctx, queue.EnqueueInput{
		Kind: jobprocessors.PhotoLightBackfillKind, DedupKey: jobprocessors.PhotoLightBackfillKind,
		Options: queue.EnqueueOptions{UniquePeriod: photoLightInterval, Priority: lowestJobPriority},
	}); err != nil {
		logger.Warn("failed to queue the photo lightness backfill", "error", err)
	}
	if _, err := queueStore.Enqueue(ctx, queue.EnqueueInput{
		Kind: jobprocessors.PhotoColourBackfillKind, DedupKey: jobprocessors.PhotoColourBackfillKind,
		Options: queue.EnqueueOptions{UniquePeriod: photoColourInterval, Priority: lowestJobPriority},
	}); err != nil {
		logger.Warn("failed to queue the cover photo colour backfill", "error", err)
	}

	var reconcilers sync.WaitGroup
	reconcilers.Go(func() {
		jobs.RunReconciler(ctx, time.Minute, uploadReconciler, uploadObjectCleaner, importCleaner)
	})
	if embedSweeper != nil {
		reconcilers.Go(func() {
			jobs.RunReconciler(ctx, conf.Embed.SweepInterval, embedSweeper)
		})
	}

	go func() {
		if err := server.Serve(ctx, nil); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("failed to serve server", "error", err)
		}
	}()

	terminateHandler(ctx, cancel, logger, server, workerClient)
	reconcilers.Wait()

	return nil
}

func newOGCardService(logger *slog.Logger, store ogcard.ImageStore) (*ogcard.Service, error) {
	medium, err := staticFiles.ReadFile("static/vendor/fredoka@v17/fredoka-500.ttf")
	if err != nil {
		return nil, fmt.Errorf("failed to read og card font: %w", err)
	}
	bold, err := staticFiles.ReadFile("static/vendor/fredoka@v17/fredoka-700.ttf")
	if err != nil {
		return nil, fmt.Errorf("failed to read og card font: %w", err)
	}
	renderer, err := ogcard.NewRenderer(ogcard.NewRendererInput{Medium: medium, Bold: bold})
	if err != nil {
		return nil, fmt.Errorf("failed to create og card renderer: %w", err)
	}
	return ogcard.NewService(ogcard.NewServiceInput{Logger: logger, Store: store, Renderer: renderer}), nil
}

func terminateHandler(
	ctx context.Context,
	cancel context.CancelFunc,
	logger *slog.Logger,
	srv *httptransport.Server,
	workerClient *river.Client[pgx.Tx],
) {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-sigCtx.Done()
	stop()
	cancel()
	logger.InfoContext(ctx, "received shutdown signal, starting graceful shutdown")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer shutdownCancel()

	if err := workerClient.Stop(shutdownCtx); err != nil {
		logger.ErrorContext(ctx, "unexpected error while stopping worker client", slog.Any("error", err))
	}

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.ErrorContext(ctx, "unexpected error while shutting down server", slog.Any("error", err))
	} else {
		logger.InfoContext(ctx, "server shutdown completed successfully")
	}
}

type newMCPHandlerInput struct {
	Logger         *slog.Logger
	Conf           *config.Config
	Provider       *oidc.Provider
	Users          transport_mcp.UserLookup
	Items          transport_mcp.ItemService
	Outfits        transport_mcp.OutfitService
	Calendar       transport_mcp.CalendarService
	Occasions      transport_mcp.OccasionService
	Wear           transport_mcp.WearService
	WishlistReader transport_mcp.WishlistReader
	WishlistWriter transport_mcp.WishlistWriter
	Weather        transport_mcp.WeatherService
	Repairs        transport_mcp.RepairService
	Colours        transport_mcp.ColourOverrideService
	Collections    transport_mcp.CollectionService
	Gaps           transport_mcp.GapsService
	Insights       transport_mcp.InsightsService
	Taste          transport_mcp.TasteService
	Trips          transport_mcp.TripService
	Visual         *visual.Service
	Imports        transport_mcp.ImportLock
	ProductImports transport_mcp.ProductImportService
	Timezones      transport_mcp.TimezoneReader
	Images         transport_mcp.ImageFetcher
}

func newMCPHandler(in newMCPHandlerInput) (transport_mcp.Handler, error) {
	scopes := transport_mcp.Scopes{Read: in.Conf.MCP.ReadScope, Write: in.Conf.MCP.WriteScope}
	serverInput := transport_mcp.NewServerInput{
		Logger: in.Logger, Version: version, Scopes: scopes,
		Items: in.Items, Outfits: in.Outfits, Calendar: in.Calendar, Occasions: in.Occasions, Wear: in.Wear,
		WishlistReader: in.WishlistReader, WishlistWriter: in.WishlistWriter, Weather: in.Weather,
		Repairs: in.Repairs, Colours: in.Colours, Collections: in.Collections, Gaps: in.Gaps, Insights: in.Insights, Taste: in.Taste, Trips: in.Trips, Imports: in.Imports, Timezones: in.Timezones,
		ProductImports: in.ProductImports, Images: in.Images,
	}
	if in.Visual != nil {
		serverInput.Visual = in.Visual
	}
	server := transport_mcp.NewServer(serverInput)
	verifier := transport_mcp.NewVerifier(transport_mcp.NewVerifierInput{
		Logger:    in.Logger,
		Verifier:  in.Provider.Verifier(&oidc.Config{SkipClientIDCheck: true}),
		Users:     in.Users,
		Audiences: in.Conf.MCP.AllowedAudiences(),
		Scopes:    scopes,
	})
	handler, err := transport_mcp.NewHandler(transport_mcp.NewHandlerInput{
		Logger: in.Logger, Server: server, Verifier: verifier,
		ResourceURL: in.Conf.MCP.ResourceURL, IssuerURL: in.Conf.OAuth.IssuerURL, Scopes: scopes,
	})
	if err != nil {
		return transport_mcp.Handler{}, fmt.Errorf("failed to create mcp handler: %w", err)
	}
	return handler, nil
}

func newVisualHandler(logger *slog.Logger, svc *visual.Service, items *service.ItemService) *handlers.VisualHandler {
	in := handlers.NewVisualHandlerInput{Logger: logger, Items: items, Validate: httptransport.NewRequestValidator()}
	if svc != nil {
		in.Visual = svc
	}
	return handlers.NewVisualHandler(in)
}
