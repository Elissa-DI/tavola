// Command api is the HTTP API entrypoint and composition root: it loads config,
// wires every dependency by hand, and starts the server with graceful shutdown.
//
//	@title			Tavola API
//	@version		0.1.0
//	@description	Modular, multi-tenant hospitality platform API.
//	@BasePath		/api/v1
//	@securityDefinitions.apikey	BearerAuth
//	@in				header
//	@name			Authorization
package main

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/captcha"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/handler"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/payment"
	"github.com/Elissa-DI/tavola/internal/realtime"
	"github.com/Elissa-DI/tavola/internal/receipt"
	"github.com/Elissa-DI/tavola/internal/repository/postgres"
	"github.com/Elissa-DI/tavola/internal/scheduler"
	"github.com/Elissa-DI/tavola/internal/security"
	"github.com/Elissa-DI/tavola/internal/seed"
	"github.com/Elissa-DI/tavola/internal/server"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/internal/sms"
	"github.com/Elissa-DI/tavola/pkg/crypto"
	"github.com/Elissa-DI/tavola/pkg/jwt"
	"github.com/Elissa-DI/tavola/pkg/logger"
	rediswrap "github.com/Elissa-DI/tavola/pkg/redis"
)

func main() {
	// 1. Config.
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	// 2. Logging.
	logger.Init(cfg.App.Env)
	log.Info().Str("app", cfg.App.Name).Str("env", cfg.App.Env).Msg("starting api")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 3. Database (feature-flagged).
	var db *pgxpool.Pool
	if cfg.DB.Enabled {
		db, err = postgres.Connect(ctx, cfg.DB)
		if err != nil {
			log.Fatal().Err(err).Msg("database connect failed")
		}
		defer db.Close()
		if err := postgres.Migrate(cfg.DB); err != nil {
			log.Fatal().Err(err).Msg("migrations failed")
		}
	} else {
		log.Warn().Msg("DB_ENABLED=false — running without a database (only /health is served)")
	}

	// 4. Redis (feature-flagged). A connect failure is non-fatal: the dependent
	//    middleware (rate limit, idempotency) fails open, so the API stays up.
	var rdb *redis.Client
	rdb, err = rediswrap.Connect(ctx, cfg.Redis)
	switch {
	case err != nil:
		log.Error().Err(err).Msg("REDIS_ENABLED=true but connect failed — continuing with Redis-backed features degraded (fail-open)")
		rdb = nil
	case rdb != nil:
		defer func() { _ = rdb.Close() }()
		log.Info().Msg("connected to redis")
	default:
		log.Warn().Msg("REDIS_ENABLED=false — rate limiting/idempotency degrade (fail-open)")
	}

	// 5. Dependency injection.
	h := &handler.Handlers{Health: handler.NewHealthHandler(db, rdb)}
	deps := middleware.Deps{Redis: rdb}

	if db != nil {
		store := postgres.NewStore(db)

		// Repositories.
		venueRepo := postgres.NewVenueRepo(store)
		userRepo := postgres.NewUserRepo(store)
		roleRepo := postgres.NewRoleRepo(store)
		permRepo := postgres.NewPermissionRepo(store)
		sessionRepo := postgres.NewSessionRepo(store)
		auditRepo := postgres.NewAuditRepo(store)
		notifRepo := postgres.NewNotificationRepo(store)
		resetRepo := postgres.NewPasswordResetRepo(store)
		platformAdminRepo := postgres.NewPlatformAdminRepo(store)
		platformSessionRepo := postgres.NewPlatformSessionRepo(store)
		mfaRecoveryRepo := postgres.NewMFARecoveryRepo(store)
		identityRepo := postgres.NewUserIdentityRepo(store)
		emailVerifyRepo := postgres.NewEmailVerificationRepo(store)
		stationRepo := postgres.NewStationRepo(store)
		menuRepo := postgres.NewMenuRepo(store)
		tableRepo := postgres.NewTableRepo(store)
		orderRepo := postgres.NewOrderRepo(store)
		waiterRepo := postgres.NewWaiterRepo(store)
		waiterCallRepo := postgres.NewWaiterCallRepo(store)
		invoiceRepo := postgres.NewInvoiceRepo(store)
		guestRepo := postgres.NewGuestRepo(store)
		loyaltyRepo := postgres.NewLoyaltyRepo(store)
		packageRepo := postgres.NewPackageRepo(store)
		subscriptionRepo := postgres.NewSubscriptionRepo(store)
		provisioningRepo := postgres.NewProvisioningRepo(store)

		// Seed the permission catalog and the default packages (both idempotent).
		if err := seed.Permissions(ctx, permRepo); err != nil {
			log.Fatal().Err(err).Msg("permission seed failed")
		}
		if err := seed.Packages(ctx, packageRepo); err != nil {
			log.Fatal().Err(err).Msg("package seed failed")
		}

		// Delivery: email + SMS senders → reusable notification dispatcher.
		var emailSender email.Sender = email.NewLogSender()
		if cfg.Email.UseSMTP {
			emailSender = email.NewSMTPSender(cfg.Email.Host, cfg.Email.Port, cfg.Email.User, cfg.Email.Password, cfg.Email.From)
		}
		dispatcher := notification.NewDispatcher(emailSender, sms.NewLogSender(), notifRepo)

		// Real-time hub: pushes new in-app notifications to connected users over
		// WebSocket. Wiring it into the dispatcher is fail-soft — notification
		// creation still succeeds when no client is connected.
		hub := realtime.NewHub()
		dispatcher.SetBroadcaster(hub)

		// Reusable branded email layout (header/footer from config props).
		mailBuilder := email.NewBuilder(email.Brand{
			Name:         cfg.Email.BrandName,
			TagLine:      cfg.Email.BrandTagLine,
			SupportEmail: cfg.Email.SupportEmail,
			Location:     cfg.Email.Location,
			Website:      cfg.Email.Website,
		})
		inviter := service.NewInviter(resetRepo, dispatcher, mailBuilder, cfg)

		// Abuse protection: failed-attempt tracking + captcha verifier.
		attempts := security.NewAttemptTracker(rdb, cfg.Auth.LockDuration)
		var verifier captcha.Verifier = captcha.NewDevVerifier()
		if cfg.Captcha.Enabled {
			// A production provider (Turnstile/reCAPTCHA/hCaptcha) implements
			// captcha.Verifier and is swapped in here. Until then the dev
			// verifier is used and logs a warning so it is never silently trusted.
			log.Warn().Str("provider", cfg.Captcha.Provider).Msg("captcha enabled but no provider wired yet — using dev verifier")
		}

		// Services.
		jwtMgr := jwt.NewManager(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)

		// MFA is wired only when an encryption key is configured (TOTP seeds are
		// stored encrypted at rest). mfaVerifier stays a nil interface when off, so
		// AuthService falls straight through to issuing tokens.
		var mfaSvc *service.MFAService
		var mfaVerifier service.MFAVerifier
		if cfg.MFA.Enabled() {
			cipher, cerr := crypto.NewCipher(cfg.MFA.EncryptionKey)
			if cerr != nil {
				log.Fatal().Err(cerr).Msg("MFA cipher init failed")
			}
			mfaSvc = service.NewMFAService(userRepo, mfaRecoveryRepo, cipher, cfg)
			mfaVerifier = mfaSvc
		} else {
			log.Warn().Msg("MFA_ENCRYPTION_KEY not set — MFA endpoints are disabled")
		}

		authSvc := service.NewAuthService(venueRepo, userRepo, roleRepo, sessionRepo, resetRepo, inviter, mfaVerifier, jwtMgr, cfg)
		verificationSvc := service.NewVerificationService(userRepo, emailVerifyRepo, dispatcher, mailBuilder, cfg)

		// Federated sign-in (Google/Apple) is wired only when a provider client ID
		// is configured; otherwise its endpoints are not registered.
		var oauthSvc *service.OAuthService
		if cfg.OAuth.Enabled() {
			oauthSvc = service.NewOAuthService(userRepo, venueRepo, identityRepo, service.NewOIDCVerifier(cfg), authSvc)
		} else {
			log.Warn().Msg("no OAuth provider configured — Google/Apple sign-in is disabled")
		}
		venueSvc := service.NewVenueService(venueRepo, userRepo, roleRepo, store, inviter)
		userSvc := service.NewUserService(userRepo, sessionRepo, roleRepo, venueRepo, store, inviter)
		accountSvc := service.NewAccountService(userRepo, sessionRepo)
		roleSvc := service.NewRoleService(roleRepo)
		notifSvc := service.NewNotificationService(notifRepo, dispatcher)
		auditSvc := service.NewAuditService(auditRepo)
		platformAuthSvc := service.NewPlatformAuthService(platformAdminRepo, platformSessionRepo, jwtMgr, cfg)
		reminderSvc := service.NewReminderService(userRepo, dispatcher, mailBuilder, cfg)
		stationSvc := service.NewStationService(stationRepo)
		menuSvc := service.NewMenuService(menuRepo, stationRepo, store)
		tableSvc := service.NewTableService(tableRepo)
		publicMenuSvc := service.NewPublicMenuService(venueRepo, menuRepo, tableRepo, waiterRepo, waiterCallRepo, dispatcher)
		orderSvc := service.NewOrderService(orderRepo, menuRepo, tableRepo, waiterRepo, waiterCallRepo, dispatcher, store)

		// Payments: a provider registry. The manual provider (cash/terminal/bank
		// transfer) is always available and the default; an online gateway is added
		// only when credentials are configured.
		providers := []payment.Provider{payment.NewManualProvider()}
		if cfg.Payment.GatewayEnabled() {
			providers = append(providers, payment.NewGatewayProvider(payment.GatewayConfig{
				Name:          cfg.Payment.GatewayName,
				APIKey:        cfg.Payment.GatewayAPIKey,
				WebhookSecret: cfg.Payment.GatewayWebhookSecret,
			}))
			log.Info().Str("gateway", cfg.Payment.GatewayName).Msg("online payment gateway registered")
		} else {
			log.Warn().Msg("no payment gateway configured — only the manual provider is available")
		}
		paymentRegistry := payment.NewRegistry(cfg.Payment.DefaultProvider, providers...)
		receiptBrand := receipt.Brand{
			Name:         cfg.Email.BrandName,
			Location:     cfg.Email.Location,
			Website:      cfg.Email.Website,
			SupportEmail: cfg.Email.SupportEmail,
		}
		invoiceSvc := service.NewInvoiceService(invoiceRepo, orderRepo, venueRepo, paymentRegistry,
			dispatcher, mailBuilder, receiptBrand, cfg.Payment.Currency, store)

		// Loyalty & guest lifecycle. It observes paid invoices to accrue rewards.
		loyaltySvc := service.NewLoyaltyService(guestRepo, loyaltyRepo, invoiceRepo, venueRepo,
			dispatcher, mailBuilder, store)
		invoiceSvc.SetPaidObserver(loyaltySvc)

		// Subscriptions & control plane: the entitlement resolver is the single
		// authoritative gate; PlanService manages the package catalog and
		// SubscriptionService attaches venues, overrides features and tracks
		// dedicated provisioning. Mutations invalidate the resolver's cache.
		entitlementResolver := service.NewEntitlementResolver(packageRepo, subscriptionRepo)
		planSvc := service.NewPlanService(packageRepo, subscriptionRepo, entitlementResolver, store)
		subscriptionSvc := service.NewSubscriptionService(subscriptionRepo, packageRepo, venueRepo, provisioningRepo, entitlementResolver)

		// Bootstrap the first platform admin from config (idempotent, no-op if
		// one already exists or no bootstrap password is set).
		if err := platformAuthSvc.Bootstrap(ctx); err != nil {
			log.Fatal().Err(err).Msg("platform admin bootstrap failed")
		}

		// Handlers.
		h.Auth = handler.NewAuthHandler(authSvc, attempts, verifier, cfg.Auth.CaptchaAfter)
		h.Verification = handler.NewVerificationHandler(verificationSvc)
		if mfaSvc != nil {
			h.MFA = handler.NewMFAHandler(mfaSvc)
		}
		if oauthSvc != nil {
			h.OAuth = handler.NewOAuthHandler(oauthSvc)
		}
		h.Platform = handler.NewPlatformHandler(platformAuthSvc, venueSvc)
		h.Role = handler.NewRoleHandler(roleSvc)
		h.Users = handler.NewUserHandler(userSvc)
		h.Account = handler.NewAccountHandler(accountSvc)
		h.Notifications = handler.NewNotificationHandler(notifSvc)
		h.Stations = handler.NewStationHandler(stationSvc)
		h.Menu = handler.NewMenuHandler(menuSvc)
		h.Tables = handler.NewTableHandler(tableSvc)
		h.Public = handler.NewPublicHandler(publicMenuSvc)
		h.Orders = handler.NewOrderHandler(orderSvc)
		h.Invoices = handler.NewInvoiceHandler(invoiceSvc)
		h.Loyalty = handler.NewLoyaltyHandler(loyaltySvc)
		h.Plan = handler.NewPlanHandler(planSvc)
		h.Subscription = handler.NewSubscriptionHandler(subscriptionSvc)
		h.WS = handler.NewWSHandler(hub, jwtMgr, sessionRepo, cfg.CORS.AllowedOrigins, cfg.App.IsProduction())

		// Middleware deps that require the DB.
		deps.Audit = auditSvc
		deps.Sessions = sessionRepo
		deps.PlatformSessions = platformSessionRepo
		deps.Entitlements = entitlementResolver

		// Recurring jobs (stop on shutdown via ctx).
		scheduler.Start(ctx, scheduler.Job{
			Name:     "temp-password-reminders",
			Interval: 24 * time.Hour,
			Run: func(ctx context.Context) error {
				_, err := reminderSvc.RunTempPasswordReminders(ctx)
				return err
			},
		})

		// Revert booked tables/rooms whose hold has lapsed back to available.
		// A near-term placeholder for the future AI camera occupancy signal,
		// which will write the same state field (see docs/FUTURE_AI_TABLE_MONITORING.md).
		scheduler.Start(ctx, scheduler.Job{
			Name:     "table-hold-release",
			Interval: time.Minute,
			Run: func(ctx context.Context) error {
				_, err := tableSvc.ReleaseExpiredHolds(ctx)
				return err
			},
		})

		// Guest lifecycle jobs: refresh stages (recency changes them even when
		// nothing is purchased), nudge lapsing guests, and send birthday rewards.
		scheduler.Start(ctx, scheduler.Job{
			Name:     "loyalty-stage-refresh",
			Interval: 12 * time.Hour,
			Run: func(ctx context.Context) error {
				_, err := loyaltySvc.RefreshStages(ctx)
				return err
			},
		})
		scheduler.Start(ctx, scheduler.Job{
			Name:     "loyalty-winback",
			Interval: 24 * time.Hour,
			Run: func(ctx context.Context) error {
				_, err := loyaltySvc.RunWinback(ctx)
				return err
			},
		})
		scheduler.Start(ctx, scheduler.Job{
			Name:     "loyalty-birthday",
			Interval: 24 * time.Hour,
			Run: func(ctx context.Context) error {
				_, err := loyaltySvc.RunBirthdayRewards(ctx)
				return err
			},
		})
	}

	// 6. Router + middleware preset.
	if cfg.App.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}
	router := gin.New()
	handler.SetupRoutes(router, h, cfg, deps)

	// 7. Serve with graceful shutdown.
	srv := server.New(cfg, router)
	if err := srv.Start(ctx); err != nil {
		log.Fatal().Err(err).Msg("server error")
	}
	log.Info().Msg("server stopped cleanly")
}
