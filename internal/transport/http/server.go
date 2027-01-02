package http

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/go-pkgz/routegroup"
	"github.com/go-playground/validator/v10"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/store/s3"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/middleware"
	"gothreads/internal/transport/http/update"
	"gothreads/internal/transport/http/views/pages"
	transport_mcp "gothreads/internal/transport/mcp"
	transport_sse "gothreads/internal/transport/sse"
	"gothreads/internal/webbotauth"
)

type Handlers struct {
	AIOff               bool
	AIJobCanceller      service.AIJobCanceller
	Health              *handlers.HealthHandler
	RequestMetrics      middleware.RequestRecorder
	Timezone            *middleware.TimezoneMiddleware
	Item                *handlers.ItemHandler
	Fit                 *handlers.FitHandler
	ItemBulk            *handlers.ItemBulkHandler
	Wardrobe            *handlers.WardrobeHandler
	Wishlist            *handlers.WishlistHandler
	Search              *handlers.SearchHandler
	Sizes               *handlers.SizesHandler
	Taste               *handlers.TasteHandler
	Trip                *handlers.TripHandler
	Auth                *handlers.AuthHandler
	Outfit              *handlers.OutfitHandler
	Wear                *handlers.WearHandler
	Calendar            *handlers.CalendarHandler
	Quick               *handlers.QuickHandler
	Sharing             *handlers.SharingHandler
	Nav                 *handlers.NavHandler
	Settings            *handlers.SettingsHandler
	Occasion            *handlers.OccasionHandler
	ColourOverride      *handlers.ColourOverrideHandler
	Weather             *handlers.WeatherHandler
	ProductPage         *handlers.ProductPageHandler
	ProductImport       *handlers.ProductImportHandler
	Shared              *handlers.SharedHandler
	SSEItem             *transport_sse.ItemHandler
	SSEOutfit           *transport_sse.OutfitHandler
	WardrobeAnalysis    *handlers.WardrobeAnalysisHandler
	Insights            *handlers.InsightsHandler
	OutfitGaps          *handlers.OutfitGapsHandler
	Repair              *handlers.RepairHandler
	Cleanout            *handlers.CleanoutHandler
	Collection          *handlers.CollectionHandler
	Visual              *handlers.VisualHandler
	SSEWardrobeAnalysis *transport_sse.WardrobeAnalysisHandler
	Formality           *handlers.FormalityHandler
	SSEFormality        *transport_sse.FormalityBackfillHandler
	Stylist             *handlers.StylistHandler
	SSEStylist          *transport_sse.StylistStreamHandler
	Import              *handlers.ImportHandler
	SSEImport           *transport_sse.ImportHandler
	MCP                 *transport_mcp.Handler
}

type BuildInfo struct {
	Version     string
	Commit      string
	Date        string
	StaticFiles embed.FS
}

type Server struct {
	logger          *slog.Logger
	server          *http.Server
	handlers        Handlers
	config          config.Server
	authMiddleware  *middleware.AuthMiddleware
	s3Client        *s3.S3Client
	build           BuildInfo
	webBotDirectory []byte
	webBotSigner    *webbotauth.Signer
	static          fs.FS
	version         string
}

func NewServer(
	logger *slog.Logger,
	hdlrs Handlers,
	conf config.Server,
	authMiddleware *middleware.AuthMiddleware,
	s3Client *s3.S3Client,
	build BuildInfo,
	webBotDirectory []byte,
	webBotSigner *webbotauth.Signer,
) *Server {
	s := &Server{
		logger:          logger,
		handlers:        hdlrs,
		config:          conf,
		authMiddleware:  authMiddleware,
		s3Client:        s3Client,
		build:           build,
		webBotDirectory: webBotDirectory,
		webBotSigner:    webBotSigner,
	}
	s.static = s.staticFS()
	s.version = s.computeVersion()
	logger.Info("build version", slog.String("version", s.version))

	mux := http.NewServeMux()
	router := s.setupRoutes(mux)

	handler := s.wrapWithReload(router)

	s.server = &http.Server{
		Addr:         fmt.Sprintf("%s:%d", conf.Host, conf.Port),
		Handler:      handler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 120 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	return s
}

var gapKeyPattern = regexp.MustCompile(`^(top|bottom|dress|shoes):[A-Za-z ]*:(casual|smart_casual|smart|formal)$`)

func NewRequestValidator() *validator.Validate {
	v := validator.New()
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		return name
	})
	if err := v.RegisterValidation("swatch", func(fl validator.FieldLevel) bool {
		return colours.Valid(fl.Field().String())
	}); err != nil {
		panic(fmt.Sprintf("failed to register swatch validation: %v", err))
	}
	// Fails when this field and the sibling named by the param are both patterned swatches.
	if err := v.RegisterValidation("not_pattern_pair", func(fl validator.FieldLevel) bool {
		other := fl.Parent().FieldByName(fl.Param())
		return !other.IsValid() || !outfitformula.IsPattern(fl.Field().String()) || !outfitformula.IsPattern(other.String())
	}); err != nil {
		panic(fmt.Sprintf("failed to register pattern pair validation: %v", err))
	}
	if err := v.RegisterValidation("gap_key", func(fl validator.FieldLevel) bool {
		return gapKeyPattern.MatchString(fl.Field().String())
	}); err != nil {
		panic(fmt.Sprintf("failed to register gap key validation: %v", err))
	}
	return v
}

func (s *Server) setupRoutes(mux *http.ServeMux) http.Handler {
	loggingMW := middleware.NewLoggingMiddleware(s.logger)
	recoveryMW := middleware.NewRecoveryMiddleware(s.logger)

	router := routegroup.New(mux)
	if s.handlers.RequestMetrics != nil {
		router.Use(middleware.Metrics(mux, s.handlers.RequestMetrics))
	}
	router.Use(middleware.NoCacheMiddleware)
	router.Use(withVersion(s.requestVersion))
	router.Use(devClock)
	router.NotFoundHandler(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		if err := pages.NotFound().Render(r.Context(), w); err != nil {
			s.logger.ErrorContext(r.Context(), "failed to render not found page", slog.Any("error", err))
		}
	})

	if err := mime.AddExtensionType(".webmanifest", "application/manifest+json"); err != nil {
		s.logger.Error("failed to register webmanifest mime type", slog.Any("error", err))
	}
	s.serveStaticFiles(router)
	router.HandleFunc("GET /service-worker.js", s.serveServiceWorker)
	if len(s.webBotDirectory) > 0 {
		router.HandleFunc("GET /.well-known/http-message-signatures-directory", s.serveWebBotDirectory)
	}
	s.registerDebugRoutes(mux)

	if s.handlers.Health != nil {
		router.HandleFunc("GET /health", s.handlers.Health.Health)
	} else {
		router.HandleFunc("GET /health", s.handleHealth)
	}
	router.HandleFunc("GET /login", s.handlers.Auth.ShowLogin)
	router.HandleFunc("GET /auth/login", s.handlers.Auth.Login)
	router.HandleFunc("GET /callback", s.handlers.Auth.Callback)
	router.HandleFunc("GET /logout", s.handlers.Auth.Logout)
	router.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/favicon-32x32.png", http.StatusMovedPermanently)
	})

	router.HandleFunc("GET /images/{key...}", handlers.NewImageProxyHandler(s.logger, s.s3Client).Serve)

	if s.handlers.MCP != nil {
		// Bearer-only: deliberately outside the cookie auth group so browser sessions can't drive it.
		router.Handle("/mcp", s.handlers.MCP.MCP)
		router.Handle(s.handlers.MCP.MetadataPath, s.handlers.MCP.Metadata)
	}

	shared := router.Group()
	shared.Use(s.handlers.Shared.Middleware)
	shared.HandleFunc("POST /s/{token}/unlock", s.handlers.Shared.Unlocked)
	shared.HandleFunc("GET /s/{token}", s.handlers.Shared.NotFound)
	shared.HandleFunc("GET /s/{token}/{rest...}", s.handlers.Shared.NotFound)
	shared.HandleFunc("GET /s/{token}/outfits/{id}", s.handlers.Shared.ShowOutfit)
	shared.HandleFunc("GET /s/{token}/collections/{id}", s.handlers.Shared.ShowCollection)
	shared.HandleFunc("GET /s/{token}/og.png", s.handlers.Shared.OGImage)

	authed := router.Group()
	authed.Use(s.authMiddleware.Middleware)
	if s.handlers.AIOff {
		authed.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(config.WithoutAI(r.Context())))
			})
		})
	}
	if s.handlers.Timezone != nil {
		authed.Use(s.handlers.Timezone.Middleware)
	}
	authed.Use(flash.Middleware(s.logger))
	notice := update.New(s.logger)
	authed.Use(notice.Middleware)
	authed.Use(s.handlers.Visual.Middleware)
	authed.Use(s.handlers.Import.WriteLock)

	authed.HandleFunc("GET /", s.handlers.Wardrobe.ShowHome)
	authed.HandleFunc("GET /nav/more", s.handlers.Nav.More)
	authed.HandleFunc("GET /version", notice.Version)
	authed.HandleFunc("GET /wardrobe", s.handlers.Wardrobe.ShowWardrobe)
	authed.HandleFunc("GET /wardrobe/backgrounds", s.handlers.ItemBulk.PhotoBackgroundReview)
	authed.HandleFunc("POST /wardrobe/backgrounds/status", s.handlers.ItemBulk.PhotoBackgroundStatus)
	authed.HandleFunc("POST /wardrobe/backgrounds/jobs/{jobID}/keep", s.handlers.ItemBulk.KeepBackgroundResult)
	authed.HandleFunc("POST /wardrobe/backgrounds/items/{id}/jobs/{jobID}/undo", s.handlers.ItemBulk.UndoBackgroundResult)
	authed.HandleFunc("POST /wardrobe/backgrounds/batches/{batchID}/undo", s.handlers.ItemBulk.UndoBackgroundBatch)
	authed.HandleFunc("GET /insights", s.handlers.Insights.Show)
	authed.HandleFunc("GET /insights/stats", handlers.RedirectToInsights)
	authed.HandleFunc("GET /insights/{year}", s.handlers.Insights.Year)
	authed.HandleFunc("GET /insights/cards/{key}", s.handlers.Insights.Card)
	authed.HandleFunc("POST /insights/cards/{key}/{action}", s.handlers.Insights.SetState)
	authed.HandleFunc("DELETE /insights/cards/{key}/state", s.handlers.Insights.ClearState)
	authed.HandleFunc("GET /gaps", s.handlers.OutfitGaps.Show)
	authed.HandleFunc("POST /gaps/rank", s.handlers.OutfitGaps.Rank)
	authed.HandleFunc("POST /gaps/wishlist", s.handlers.OutfitGaps.AddToWishlist)
	authed.HandleFunc("GET /wardrobe/clean-out", s.handlers.Cleanout.Show)
	authed.HandleFunc("POST /wardrobe/clean-out", s.handlers.Cleanout.Start)
	authed.HandleFunc("POST /wardrobe/clean-out/decisions", s.handlers.Cleanout.Decide)
	authed.HandleFunc("POST /wardrobe/clean-out/undo", s.handlers.Cleanout.Undo)
	authed.HandleFunc("POST /wardrobe/clean-out/apply", s.handlers.Cleanout.Apply)
	authed.HandleFunc("DELETE /wardrobe/clean-out/{id}", s.handlers.Cleanout.Discard)
	authed.HandleFunc("GET /wardrobe/analysis", handlers.RedirectToInsights)
	authed.HandleFunc("POST /wardrobe/analysis", s.handlers.WardrobeAnalysis.Analyse)
	authed.HandleFunc("GET /wardrobe/analysis/events", auth.WithAuthenticatedUser(func(w http.ResponseWriter, r *http.Request, user auth.User) {
		s.handlers.SSEWardrobeAnalysis.StreamEvents(w, r, user.UserID)
	}))
	authed.HandleFunc("GET /ask", s.handlers.Stylist.Show)
	authed.HandleFunc("GET /ask/new", s.handlers.Stylist.New)
	authed.HandleFunc("GET /ask/{id}", s.handlers.Stylist.ShowConversation)
	authed.HandleFunc("GET /ask/conversations", s.handlers.Stylist.Conversations)
	authed.HandleFunc("PUT /ask/conversations/{id}", s.handlers.Stylist.Rename)
	authed.HandleFunc("DELETE /ask/conversations/{id}", s.handlers.Stylist.Delete)
	authed.HandleFunc("POST /ask", s.handlers.Stylist.Ask)
	authed.HandleFunc("POST /ask/wear", s.handlers.Stylist.Wear)
	authed.HandleFunc("GET /ask/stream", s.handlers.SSEStylist.Stream)

	authed.HandleFunc("GET /search", s.handlers.Search.Search)
	authed.HandleFunc("GET /search/looks-like", s.handlers.Visual.LooksLike)
	authed.HandleFunc("POST /search/photo", s.handlers.Visual.SearchPhoto)
	registerWishlistRoutes(authed, s.handlers.Wishlist)
	if canceller := s.handlers.AIJobCanceller; canceller != nil {
		authed.HandleFunc("POST /wishlist/{id}/buy-check/cancel/{jobID}", handlers.CancelAI(handlers.CancelAIInput{Canceller: canceller, Kind: service.BuyCheckJobKind, Next: s.handlers.Wishlist.BuyCheckStatus}))
		authed.HandleFunc("POST /items/{id}/fit/cancel/{jobID}", handlers.CancelAI(handlers.CancelAIInput{Canceller: canceller, Kind: service.ItemFitJobKind}))
		authed.HandleFunc("POST /outfits/{id}/rating/cancel/{jobID}", handlers.CancelAI(handlers.CancelAIInput{Canceller: canceller, Kind: service.OutfitRateJobKind, Next: s.handlers.Outfit.ShowRating}))
		authed.HandleFunc("POST /outfits/suggest/cancel", handlers.CancelSuggestion(handlers.CancelSuggestionInput{Canceller: canceller, Validate: NewRequestValidator()}))
	}

	authed.HandleFunc("GET /trips", s.handlers.Trip.List)
	authed.HandleFunc("GET /trips/new", s.handlers.Trip.NewTrip)
	authed.HandleFunc("POST /trips/new", s.handlers.Trip.Create)
	authed.HandleFunc("GET /trips/{id}", s.handlers.Trip.Show)
	authed.HandleFunc("POST /trips/{id}/settings", s.handlers.Trip.Settings)
	authed.HandleFunc("POST /trips/{id}/delete", s.handlers.Trip.Delete)
	authed.HandleFunc("POST /trips/{id}/look", s.handlers.Trip.Look)
	authed.HandleFunc("GET /trips/{id}/days/{date}/pick", s.handlers.Trip.DayPicker)
	authed.HandleFunc("POST /trips/{id}/days/{date}/outfit", s.handlers.Trip.PickDayOutfit)
	authed.HandleFunc("POST /trips/{id}/days/{date}/clear", s.handlers.Trip.ClearDay)
	authed.HandleFunc("GET /trips/{id}/days/{date}/build", s.handlers.Trip.Build)
	authed.HandleFunc("POST /trips/{id}/days/{date}/build", s.handlers.Trip.SaveBuild)
	authed.HandleFunc("POST /trips/{id}/days/{date}/draft", s.handlers.Trip.SaveDraft)
	authed.HandleFunc("POST /trips/{id}/days/{date}/suggest", s.handlers.Trip.Suggest)
	authed.HandleFunc("GET /trips/{id}/confirm", s.handlers.Trip.ConfirmSheet)
	authed.HandleFunc("POST /trips/{id}/confirm", s.handlers.Trip.ConfirmTripDays)
	authed.HandleFunc("POST /trips/{id}/move", s.handlers.Trip.Move)
	authed.HandleFunc("POST /trips/{id}/extra", s.handlers.Trip.Extra)
	authed.HandleFunc("POST /trips/{id}/laundry/wash", s.handlers.Trip.WashLaundry)
	authed.HandleFunc("POST /trips/{id}/laundry/ignore", s.handlers.Trip.IgnoreLaundry)
	authed.HandleFunc("POST /trips/{id}/wash-prompt/{action}", s.handlers.Trip.WashPrompt)
	authed.HandleFunc("POST /trips/{id}/packing", s.handlers.Trip.Packing)
	authed.HandleFunc("POST /trips/{id}/fill", s.handlers.Trip.Fill)
	authed.HandleFunc("GET /trips/{id}/fill/{jobID}", s.handlers.Trip.FillStatus)

	authed.HandleFunc("GET /collections", s.handlers.Collection.List)
	authed.HandleFunc("POST /collections", s.handlers.Collection.Create)
	authed.HandleFunc("GET /collections/{id}", s.handlers.Collection.Show)
	authed.HandleFunc("PUT /collections/{id}", s.handlers.Collection.Update)
	authed.HandleFunc("DELETE /collections/{id}", s.handlers.Collection.Delete)
	authed.HandleFunc("GET /collections/{id}/picker", s.handlers.Collection.Picker)
	authed.HandleFunc("POST /collections/{id}/items", s.handlers.Collection.AddItems)
	authed.HandleFunc("DELETE /collections/{id}/items/{itemID}", s.handlers.Collection.RemoveItem)
	authed.HandleFunc("GET /items/{id}/collections", s.handlers.Collection.ItemChecklist)

	authed.HandleFunc("GET /items", s.handlers.Item.ListItems)
	authed.HandleFunc("GET /items/new", s.handlers.Item.ShowNewItem)
	authed.HandleFunc("GET /items/new/queue", s.handlers.Item.ListUploadQueue)
	authed.HandleFunc("POST /items", s.handlers.Item.CreateItem)
	authed.HandleFunc("GET /items/uploads", s.handlers.Item.ListUploads)
	authed.HandleFunc("GET /items/uploads/events", auth.WithAuthenticatedUser(func(w http.ResponseWriter, r *http.Request, user auth.User) {
		s.handlers.SSEItem.StreamUploadEvents(w, r, user.UserID)
	}))
	authed.HandleFunc("POST /items/upload", s.handlers.Item.UploadAndAnalyze)
	authed.HandleFunc("POST /share-target", s.handlers.Item.ShareTarget)
	authed.HandleFunc("POST /items/uploads/{jobID}/retry", s.handlers.Item.RetryUpload)
	authed.HandleFunc("POST /items/uploads/{jobID}/photo", s.handlers.Item.ReuploadPhoto)
	authed.HandleFunc("POST /items/by-hand", s.handlers.Item.CreateByHand)
	authed.HandleFunc("POST /items/bulk", s.handlers.ItemBulk.Update)
	authed.HandleFunc("GET /items/bulk/copies", s.handlers.ItemBulk.CopiesPanel)
	authed.HandleFunc("GET /items/formality", s.handlers.Formality.Review)
	authed.HandleFunc("POST /items/formality/backfill", s.handlers.Formality.Start)
	authed.HandleFunc("POST /items/formality/accept", s.handlers.Formality.Accept)
	authed.HandleFunc("GET /items/formality/events", auth.WithAuthenticatedUser(func(w http.ResponseWriter, r *http.Request, user auth.User) {
		s.handlers.SSEFormality.StreamEvents(w, r, user.UserID)
	}))
	authed.HandleFunc("POST /items/product-page", s.handlers.ProductPage.FillFromLink)
	authed.HandleFunc("GET /items/from-link", s.handlers.ProductImport.ShowFromLink)
	authed.HandleFunc("POST /items/from-link/batch", s.handlers.ProductImport.Batch)
	authed.HandleFunc("POST /items/imports/{jobID}/retry", s.handlers.ProductImport.Retry)
	authed.HandleFunc("GET /items/{id}", s.handlers.Item.GetItem)
	authed.HandleFunc("GET /items/{id}/edit", s.handlers.Item.EditItem)
	authed.HandleFunc("PUT /items/{id}", s.handlers.Item.UpdateItem)
	authed.HandleFunc("GET /items/{id}/photos", s.handlers.Item.Photos)
	authed.HandleFunc("POST /items/{id}/photos", s.handlers.Item.AddPhoto)
	authed.HandleFunc("DELETE /items/{id}/photos/{photoID}", s.handlers.Item.DeletePhoto)
	authed.HandleFunc("POST /items/{id}/photos/{photoID}/cover", s.handlers.Item.SetPhotoAsCover)
	authed.HandleFunc("POST /items/{id}/photos/{photoID}/background", s.handlers.Item.QueuePhotoBackground)
	authed.HandleFunc("GET /items/{id}/photos/background/{jobID}", s.handlers.Item.PhotoBackgroundStatus)
	authed.HandleFunc("POST /items/{id}/photos/background/{jobID}/undo", s.handlers.Item.UndoPhotoBackground)
	authed.HandleFunc("DELETE /items/{id}", s.handlers.Item.DeleteItem)
	authed.HandleFunc("POST /items/{id}/publish", s.handlers.Item.PublishItem)
	authed.HandleFunc("PUT /items/{id}/favourite", s.handlers.Item.SetFavourite)
	authed.HandleFunc("DELETE /items/{id}/favourite", s.handlers.Item.SetFavourite)
	authed.HandleFunc("PUT /items/{id}/in-wash", s.handlers.Item.SetInWash)
	authed.HandleFunc("DELETE /items/{id}/in-wash", s.handlers.Item.SetInWash)
	authed.HandleFunc("POST /items/{id}/archive", s.handlers.Item.ArchiveItem)
	authed.HandleFunc("POST /items/{id}/unarchive", s.handlers.Item.UnarchiveItem)
	authed.HandleFunc("POST /items/{id}/clone", s.handlers.Item.CloneItem)
	authed.HandleFunc("GET /items/{id}/copies", s.handlers.Item.Copies)
	authed.HandleFunc("POST /items/{id}/copies", s.handlers.Item.AddCopy)
	authed.HandleFunc("POST /items/{id}/copies/archive", s.handlers.Item.ArchiveCopy)
	authed.HandleFunc("POST /items/{id}/care", s.handlers.Item.SuggestCare)
	authed.HandleFunc("POST /items/{id}/swatch", s.handlers.Item.SuggestSwatch)
	authed.HandleFunc("POST /items/{id}/formality/suggest", s.handlers.Item.SuggestFormality)
	authed.HandleFunc("POST /items/{id}/pattern", s.handlers.Item.SuggestPattern)
	authed.HandleFunc("POST /items/{id}/care-icons", s.handlers.Item.SuggestCareIcons)
	authed.HandleFunc("POST /items/{id}/style-matches", s.handlers.Item.StyleMatches)
	authed.HandleFunc("GET /items/{id}/style-matches", s.handlers.Item.StyleMatchesIdle)
	authed.HandleFunc("GET /items/{id}/similar", s.handlers.Visual.Similar)
	authed.HandleFunc("GET /items/{id}/duplicates", s.handlers.Visual.Duplicates)
	authed.HandleFunc("POST /items/{id}/mark-copy", s.handlers.Visual.MarkCopy)
	authed.HandleFunc("POST /items/{id}/duplicates/dismiss", s.handlers.Visual.DismissDuplicate)
	authed.HandleFunc("POST /items/{id}/wear", s.handlers.Wear.LogWear)
	authed.HandleFunc("POST /items/{id}/wash", s.handlers.Wear.MarkWashed)
	authed.HandleFunc("GET /items/{id}/wears", s.handlers.Wear.ListItemWear)
	authed.HandleFunc("GET /items/{id}/repairs", s.handlers.Repair.Panel)
	authed.HandleFunc("GET /items/{id}/repairs/new", s.handlers.Repair.NewForm)
	authed.HandleFunc("GET /items/{id}/repairs/conflicts", s.handlers.Repair.Conflicts)
	authed.HandleFunc("POST /items/{id}/repairs", s.handlers.Repair.Create)
	authed.HandleFunc("GET /repairs", s.handlers.Repair.List)
	authed.HandleFunc("POST /repairs", s.handlers.Repair.CreateRepair)
	authed.HandleFunc("GET /repairs/new", s.handlers.Repair.NewRepairForm)
	authed.HandleFunc("GET /repairs/items", s.handlers.Repair.ItemOptions)
	authed.HandleFunc("GET /repairs/conflicts", s.handlers.Repair.Conflicts)
	authed.HandleFunc("GET /repairs/{id}/edit", s.handlers.Repair.EditForm)
	authed.HandleFunc("PUT /repairs/{id}", s.handlers.Repair.Update)
	authed.HandleFunc("DELETE /repairs/{id}", s.handlers.Repair.Delete)
	authed.HandleFunc("GET /repairs/{id}/collect", s.handlers.Repair.CollectForm)
	authed.HandleFunc("POST /repairs/{id}/complete", s.handlers.Repair.Complete)
	authed.HandleFunc("POST /repairs/{id}/reopen", s.handlers.Repair.Reopen)
	authed.HandleFunc("POST /repairs/{id}/photos", s.handlers.Repair.AddPhoto)
	authed.HandleFunc("DELETE /repairs/{id}/photos/{photoID}", s.handlers.Repair.DeletePhoto)
	authed.HandleFunc("GET /items/{id}/fit", s.handlers.Fit.Partial)
	authed.HandleFunc("PUT /items/{id}/fit", s.handlers.Fit.SetLevel)
	authed.HandleFunc("POST /items/{id}/fit/checks", s.handlers.Fit.StartCheck)
	authed.HandleFunc("GET /items/{id}/fit/checks/{checkID}", s.handlers.Fit.ShowCheck)
	authed.HandleFunc("POST /items/{id}/fit/checks/{checkID}/save", s.handlers.Fit.SaveCheck)
	authed.HandleFunc("POST /items/{id}/fit/checks/{checkID}/discard", s.handlers.Fit.DiscardCheck)
	authed.HandleFunc("GET /items/{id}/fit/photos", s.handlers.Fit.ShowPhotos)
	authed.HandleFunc("POST /items/{id}/fit/photos/{pose}", s.handlers.Fit.UploadPhoto)
	authed.HandleFunc("DELETE /items/{id}/fit/photos/{pose}", s.handlers.Fit.DeletePhoto)
	authed.HandleFunc("GET /fit/rules/{category}", s.handlers.Fit.ShowRules)
	authed.HandleFunc("POST /fit/rules/{category}", s.handlers.Fit.AddRule)
	authed.HandleFunc("POST /fit/rules/{category}/accept", s.handlers.Fit.AcceptRule)
	authed.HandleFunc("PUT /fit/rules/{category}/{ruleID}", s.handlers.Fit.UpdateRule)
	authed.HandleFunc("POST /fit/rules/{category}/{ruleID}/move", s.handlers.Fit.MoveRule)
	authed.HandleFunc("DELETE /fit/rules/{category}/{ruleID}", s.handlers.Fit.DeleteRule)
	authed.HandleFunc("POST /fit/guides", s.handlers.Fit.AddLinkGuide)
	authed.HandleFunc("POST /fit/guides/photo", s.handlers.Fit.AddPhotoGuide)
	authed.HandleFunc("DELETE /fit/guides/{guideID}", s.handlers.Fit.DeleteGuide)
	authed.HandleFunc("POST /fit/guides/{guideID}/suggest", s.handlers.Fit.SuggestRules)
	authed.HandleFunc("GET /fit/guides/{guideID}/suggestions/{jobID}", s.handlers.Fit.RuleSuggestions)
	authed.HandleFunc("DELETE /items/{id}/wears/{wearID}", s.handlers.Wear.DeleteWear)

	authed.HandleFunc("GET /quick", s.handlers.Quick.ShowQuick)
	authed.HandleFunc("GET /quick/queued", s.handlers.Quick.Queued)
	authed.HandleFunc("POST /quick/wear", s.handlers.Quick.Wear)
	authed.HandleFunc("POST /quick/undo", s.handlers.Quick.Undo)
	authed.HandleFunc("GET /calendar", s.handlers.Calendar.ShowCalendar)
	authed.HandleFunc("POST /calendar/fill", s.handlers.Calendar.FillEmptyDays)
	authed.HandleFunc("GET /calendar/summary", s.handlers.Calendar.ShowSummary)
	authed.HandleFunc("GET /calendar/month", s.handlers.Calendar.ShowMonth)
	authed.HandleFunc("GET /calendar/forecast", s.handlers.Calendar.ShowForecast)
	authed.HandleFunc("GET /calendar/warnings", s.handlers.Calendar.ShowWarnings)
	authed.HandleFunc("GET /calendar/past-plans", s.handlers.Calendar.ShowPastPlans)
	authed.HandleFunc("POST /calendar/entries", s.handlers.Calendar.AddEntries)
	authed.HandleFunc("GET /calendar/days/{date}/edit", s.handlers.Calendar.EditDay)
	authed.HandleFunc("GET /calendar/days/{date}/outfits", s.handlers.Calendar.ShowDayOutfits)
	authed.HandleFunc("PUT /calendar/days/{date}", s.handlers.Calendar.SetDay)
	authed.HandleFunc("DELETE /calendar/days/{date}", s.handlers.Calendar.ClearDay)
	authed.HandleFunc("POST /calendar/days/{date}/surprise", s.handlers.Calendar.SurpriseDay)
	authed.HandleFunc("GET /calendar/days/{date}/pieces", s.handlers.Calendar.SearchPieces)
	authed.HandleFunc("POST /calendar/days/{date}/pieces", s.handlers.Calendar.AddPieces)
	authed.HandleFunc("POST /calendar/days/{date}/worn", s.handlers.Calendar.ConfirmDay)
	authed.HandleFunc("DELETE /calendar/days/{date}/entries/{entry}", s.handlers.Calendar.ClearDay)
	authed.HandleFunc("POST /calendar/days/{date}/entries/{entry}/worn", s.handlers.Calendar.ConfirmDay)
	authed.HandleFunc("DELETE /calendar/days/{date}/entries/{entry}/worn", s.handlers.Calendar.UnlogDay)
	authed.HandleFunc("PUT /calendar/days/{date}/entries/{entry}/occasions", s.handlers.Calendar.SetDayOccasions)
	authed.HandleFunc("PUT /calendar/days/{date}/entries/{entry}/main", s.handlers.Calendar.MakeMain)
	authed.HandleFunc("POST /calendar/days/{date}/entries/{entry}/save-outfit", s.handlers.Calendar.SaveEntryOutfit)
	authed.HandleFunc("GET /calendar/entries/{entry}/swap", s.handlers.Calendar.ShowSwap)
	authed.HandleFunc("PUT /calendar/entries/{entry}/items", s.handlers.Calendar.SetEntryItems)

	authed.HandleFunc("GET /sizes", s.handlers.Sizes.Show)
	authed.HandleFunc("PUT /sizes/units", s.handlers.Sizes.SetUnits)
	authed.HandleFunc("PUT /sizes/measurements", s.handlers.Sizes.SetMeasurements)
	authed.HandleFunc("POST /sizes/mine", s.handlers.Sizes.SaveMySize)
	authed.HandleFunc("DELETE /sizes/mine/{id}", s.handlers.Sizes.DeleteMySize)
	authed.HandleFunc("GET /taste", s.handlers.Taste.Show)
	authed.HandleFunc("DELETE /taste", s.handlers.Taste.Forget)
	authed.HandleFunc("GET /taste/refresh", s.handlers.Taste.RefreshStatus)
	authed.HandleFunc("POST /taste/refresh", s.handlers.Taste.Refresh)
	authed.HandleFunc("PUT /taste/summary", s.handlers.Taste.SaveSummary)
	authed.HandleFunc("POST /taste/pending/accept", s.handlers.Taste.AcceptPending)
	authed.HandleFunc("POST /taste/pending/dismiss", s.handlers.Taste.DismissPending)
	authed.HandleFunc("GET /settings", s.handlers.Settings.ShowSettings)
	authed.HandleFunc("GET /settings/export", s.handlers.Settings.Export)
	authed.HandleFunc("POST /settings/import", s.handlers.Import.Upload)
	authed.HandleFunc("GET /settings/import/{id}", s.handlers.Import.Show)
	authed.HandleFunc("POST /settings/import/{id}/confirm", s.handlers.Import.Confirm)
	authed.HandleFunc("GET /settings/import/{id}/events", s.handlers.SSEImport.StreamEvents)
	authed.HandleFunc("GET /settings/import/{id}/backup", s.handlers.Import.Backup)
	authed.HandleFunc("POST /settings/import/{id}/restore", s.handlers.Import.Restore)
	authed.HandleFunc("POST /account/delete", s.handlers.Settings.DeleteAccount)
	authed.HandleFunc("PUT /settings/location", s.handlers.Settings.SetLocation)
	authed.HandleFunc("DELETE /settings/location", s.handlers.Settings.ClearLocation)
	authed.HandleFunc("PUT /settings/laundry-threshold", s.handlers.Settings.SetLaundryThresholds)
	authed.HandleFunc("PUT /settings/builder", s.handlers.Settings.SetBuilderPrefs)
	authed.HandleFunc("PUT /settings/min-fit", s.handlers.Settings.SetMinFit)
	authed.HandleFunc("PUT /settings/taste", s.handlers.Settings.SetTaste)
	authed.HandleFunc("GET /settings/occasions", s.handlers.Occasion.List)
	authed.HandleFunc("POST /settings/occasions", s.handlers.Occasion.Add)
	authed.HandleFunc("PUT /settings/occasions/{id}", s.handlers.Occasion.Rename)
	authed.HandleFunc("DELETE /settings/occasions/{id}", s.handlers.Occasion.Archive)
	authed.HandleFunc("GET /settings/colour-pairs", s.handlers.ColourOverride.List)
	authed.HandleFunc("POST /settings/colour-pairs", s.handlers.ColourOverride.Set)
	authed.HandleFunc("DELETE /settings/colour-pairs", s.handlers.ColourOverride.Remove)
	authed.HandleFunc("GET /weather/today", s.handlers.Weather.ShowToday)
	authed.HandleFunc("GET /sharing", s.handlers.Sharing.ShowSharing)
	authed.HandleFunc("POST /sharing/links", s.handlers.Sharing.CreateLink)
	authed.HandleFunc("DELETE /sharing/links/{id}", s.handlers.Sharing.RevokeLink)

	authed.HandleFunc("GET /outfits", s.handlers.Outfit.ShowOutfits)
	authed.HandleFunc("GET /outfits/new", s.handlers.Outfit.ShowOutfitBuilder)
	authed.HandleFunc("GET /outfits/new/gopher", s.handlers.Outfit.ShowBuilderGopher)
	authed.HandleFunc("GET /outfits/new/picker", s.handlers.Outfit.ShowBuilderPicker)
	authed.HandleFunc("POST /outfits", s.handlers.Outfit.CreateOutfit)
	authed.HandleFunc("POST /outfits/drafts", s.handlers.Outfit.CreateDraft)
	authed.HandleFunc("PUT /outfits/{id}/draft", s.handlers.Outfit.SaveDraft)
	authed.HandleFunc("DELETE /outfits/{id}/draft", s.handlers.Outfit.DeleteDraft)
	authed.HandleFunc("POST /outfits/{id}/publish", s.handlers.Outfit.PublishDraft)
	authed.HandleFunc("POST /outfits/{id}/add-item/link", s.handlers.Outfit.AddItemFromLink)
	authed.HandleFunc("POST /outfits/{id}/add-item/photo", s.handlers.Outfit.AddItemFromPhoto)
	authed.HandleFunc("GET /outfits/{id}/add-item/{jobID}", s.handlers.Outfit.ShowPendingItem)
	authed.HandleFunc("GET /outfits/{id}", s.handlers.Outfit.GetOutfit)
	authed.HandleFunc("GET /outfits/{id}/edit", s.handlers.Outfit.ShowEditOutfit)
	authed.HandleFunc("PUT /outfits/{id}", s.handlers.Outfit.UpdateOutfit)
	authed.HandleFunc("POST /outfits/{id}/undo-edit", s.handlers.Outfit.UndoOutfitEdit)
	authed.HandleFunc("DELETE /outfits/{id}", s.handlers.Outfit.DeleteOutfit)
	authed.HandleFunc("POST /outfits/{id}/save", s.handlers.Outfit.SaveOutfit)
	authed.HandleFunc("POST /outfits/{id}/unsave", s.handlers.Outfit.RemoveFromSaved)
	authed.HandleFunc("PUT /outfits/{id}/favourite", s.handlers.Outfit.SetFavourite)
	authed.HandleFunc("DELETE /outfits/{id}/favourite", s.handlers.Outfit.SetFavourite)
	authed.HandleFunc("POST /outfits/{id}/photos", s.handlers.Outfit.UploadPhoto)
	authed.HandleFunc("POST /outfits/{id}/plan/move", s.handlers.Outfit.MovePlan)
	authed.HandleFunc("DELETE /outfits/{id}/photos/{photoID}", s.handlers.Outfit.DeletePhoto)
	authed.HandleFunc("GET /outfits/ai/events", auth.WithAuthenticatedUser(func(w http.ResponseWriter, r *http.Request, user auth.User) {
		s.handlers.SSEOutfit.StreamAIEvents(w, r, user.UserID)
	}))
	authed.HandleFunc("POST /outfits/suggest", s.handlers.Outfit.SuggestOutfit)
	authed.HandleFunc("POST /outfits/{id}/rate", s.handlers.Outfit.RateOutfit)
	authed.HandleFunc("GET /outfits/{id}/rating", s.handlers.Outfit.ShowRating)
	authed.HandleFunc("PUT /outfits/{id}/manual-rating", s.handlers.Outfit.SetManualRating)
	authed.HandleFunc("DELETE /outfits/{id}/manual-rating", s.handlers.Outfit.SetManualRating)
	authed.HandleFunc("POST /outfits/name", s.handlers.Outfit.NameOutfit)

	return recoveryMW.Middleware(loggingMW.Middleware(router))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": s.build.Version,
		"commit":  s.build.Commit,
		"date":    s.build.Date,
	}); err != nil {
		s.logger.Error("failed to encode health response", "error", err)
	}
}

func (s *Server) serveWebBotDirectory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/http-message-signatures-directory+json")
	input, signature := s.webBotSigner.SignDirectoryResponse(r.Host)
	w.Header().Set("Signature-Input", input)
	w.Header().Set("Signature", signature)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.webBotDirectory)
}

func (s *Server) Serve(ctx context.Context, _ http.Handler) error {
	return s.server.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.InfoContext(ctx, "shutting down server")
	return s.server.Shutdown(ctx)
}
