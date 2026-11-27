package main

import (
	"context"
	"database/sql"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/otpgateway/v3/internal/admin"
	"github.com/knadh/otpgateway/v3/internal/audit"
	"github.com/knadh/otpgateway/v3/internal/metrics"
	"github.com/knadh/otpgateway/v3/internal/security"
	"github.com/knadh/otpgateway/v3/internal/store"
	"github.com/knadh/otpgateway/v3/internal/store/redis"
	"github.com/knadh/otpgateway/v3/pkg/models"
	"github.com/knadh/otpgateway/v3/web"
	"github.com/knadh/stuffbin"
	"github.com/zerodha/logf"

	// SQLite driver
	_ "github.com/mattn/go-sqlite3"
	// PostgreSQL driver
	_ "github.com/jackc/pgx/v5/stdlib"
)

// App is the global app context that groups the necessary
// controls (db, config etc.) to be injected into the HTTP handlers.
type App struct {
	store        store.Store
	providers    map[string]*provider
	providerTpls map[string]*providerTpl
	lo           logf.Logger
	tpl          *template.Template
	fs           stuffbin.FileSystem
	constants    constants
}

var (
	lo = log.New(os.Stdout, "", log.Ldate|log.Ltime|log.Lshortfile)
	ko = koanf.New(".")

	// Version of the build injected at build time.
	buildString = "unknown"
)

func main() {
	initConfig()

	app := &App{
		fs:        initFS(os.Args[0]),
		providers: initProviders(ko),
		lo:        initLogger(ko.Bool("app.enable_debug_logs")),

		constants: constants{
			OtpTTL:         ko.MustDuration("app.otp_ttl") * time.Second,
			OtpMaxAttempts: ko.MustInt("app.otp_max_attempts"),
			OtpMaxGenerate: ko.MustInt("app.otp_max_generate"),
			RootURL:        strings.TrimRight(ko.String("app.root_url"), "/"),
			LogoURL:        ko.String("app.logo_url"),
			FaviconURL:     ko.String("app.favicon_url"),
		},
	}

	// Initialize Redis store and Phase 1 extensions.
	var rc redis.Conf
	ko.UnmarshalWithConf("store.redis", &rc, koanf.UnmarshalConf{Tag: "json"})
	rdbStore := redis.New(rc)
	app.store = rdbStore

	// Check if the Redis server is available by sending a Ping.
	if err := app.store.Ping(); err != nil {
		log.Fatalf("failed to connect to redis: %v", err)
	}

	// Compile static templates.
	tpl, err := stuffbin.ParseTemplatesGlob(nil, app.fs, "/static/*.html")
	if err != nil {
		app.lo.Fatal("error compiling template", "error", err)
	}
	app.tpl = tpl

	authCreds := initAuth()
	if len(authCreds) == 0 {
		app.lo.Fatal("no auth entries found in config")
	}

	// Initialize Phase 1 hardened v1 dependencies.
	slogger := security.NewLogger(os.Getenv("LOG_LEVEL"), os.Getenv("LOG_FORMAT"), os.Stdout)

	// Initialize persistent audit store (SQLite or PostgreSQL).
	// Falls back to NoopStore only if AUDIT_DRIVER=none is explicitly set.
	auditDriver := os.Getenv("AUDIT_DRIVER")
	if auditDriver == "" {
		auditDriver = "sqlite" // default to SQLite for production
	}

	var auditStore audit.Store = audit.NoopStore{}
	var sqlStore *audit.SQLStore
	if auditDriver != "none" {
		var db *sql.DB
		var isPostgres bool
		var err error

		if auditDriver == "postgres" {
			dbURL := os.Getenv("DATABASE_URL")
			if dbURL == "" {
				app.lo.Fatal("DATABASE_URL must be set when AUDIT_DRIVER=postgres")
			}
			db, err = sql.Open("pgx", dbURL)
			isPostgres = true
		} else { // sqlite
			sqlitePath := os.Getenv("SQLITE_PATH")
			if sqlitePath == "" {
				sqlitePath = "./data/otp_audit.db"
			}
			if err := os.MkdirAll(filepath.Dir(sqlitePath), 0o750); err != nil {
				app.lo.Fatal("failed to create sqlite data directory", "error", err)
			}
			db, err = sql.Open("sqlite3", sqlitePath+"?_journal_mode=WAL&_busy_timeout=5000")
		}

		if err != nil {
			app.lo.Fatal("failed to open audit database", "error", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		sqlStore, err = audit.NewSQLStore(ctx, db, isPostgres)
		if err != nil {
			app.lo.Fatal("failed to initialize audit store", "error", err)
		}
		auditStore = sqlStore
	}

	auditLogger := audit.NewAsyncLogger(auditStore, slogger, 1024)
	prunerCtx, prunerCancel := context.WithCancel(context.Background())
	defer prunerCancel()
	if sqlStore != nil {
		audit.StartRetentionPruner(prunerCtx, auditStore, 90, slogger)
	}
	metricsReg := metrics.NewRegistry()

	apiPepper := os.Getenv("API_KEY_PEPPER")
	v1Secrets := make(map[string]string, len(authCreds))
	for ns, rawSecret := range authCreds {
		v1Secrets[ns] = security.HMACSHA256Hex(rawSecret, apiPepper)
	}
	v1Providers := make(map[string]models.Provider)
	for name, p := range app.providers {
		switch name {
		case "resend":
			v1Providers["email"] = p.provider
		case "smtp":
			if _, exists := v1Providers["email"]; !exists {
				v1Providers["email"] = p.provider
			}
		case "sms_failover":
			v1Providers["sms"] = p.provider
		default:
			if _, exists := v1Providers["sms"]; !exists {
				v1Providers["sms"] = p.provider
			}
		}
	}

	v1 := &v1Deps{
		secRedis:         redis.NewSecurityExt(rdbStore.Client()),
		auditLog:         auditLogger,
		metrics:          metricsReg,
		slog:             slogger,
		providers:        v1Providers,
		appSecrets:       v1Secrets,
		apiKeyPepper:     apiPepper,
		auditPepper:      os.Getenv("AUDIT_PEPPER"),
		allowedCountries: []string{"IN"},
		otpLength:        6,
		otpTTL:           app.constants.OtpTTL,
		maxAttempts:      app.constants.OtpMaxAttempts,
		maxSendsPerHour:  3,
		resendCooldown:   60 * time.Second,
	}

	// Register HTTP handlers.
	startTime := time.Now()
	r := chi.NewRouter()
	r.Use(v1.recoverMiddleware)
	r.Use(v1.accessLogMiddleware)
	r.Use(v1.requestGuardMiddleware)

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("otp-service"))
	})
	r.Get("/live", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":         "alive",
			"uptime_seconds": int(time.Since(startTime).Seconds()),
		})
	})
	r.Get("/ready", func(w http.ResponseWriter, r *http.Request) {
		redisStatus := "ok"
		if err := rdbStore.Ping(); err != nil {
			redisStatus = "unavailable"
		}
		dbStatus := "disabled"
		if sqlStore != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			if err := sqlStore.Ping(ctx); err != nil {
				dbStatus = "unavailable"
			} else {
				dbStatus = "ok"
			}
			cancel()
		}
		code := http.StatusOK
		overall := "ready"
		if redisStatus != "ok" || dbStatus == "unavailable" {
			code = http.StatusServiceUnavailable
			overall = "not_ready"
		}
		writeJSON(w, code, map[string]any{
			"status":   overall,
			"redis":    redisStatus,
			"audit_db": dbStatus,
		})
	})
	r.Get("/metrics", metricsReg.Handler())

	// Hardened v1 API endpoints.
	r.Post("/api/v1/otp/send", v1.hmacAuthMiddleware(v1.handleSend))
	r.Post("/api/v1/otp/verify", v1.hmacAuthMiddleware(v1.handleVerify))
	r.Post("/api/v1/otp/resend", v1.hmacAuthMiddleware(v1.handleResend))

	// Internal Admin REST API & embedded UI (enabled when ADMIN_SECRET is set; blocked by Nginx publicly).
	if adminSecret := os.Getenv("ADMIN_SECRET"); adminSecret != "" {
		sandbox := &admin.SandboxDeps{
			SecRedis:  v1.secRedis,
			AuditLog:  auditLogger,
			AppDB:     sqlStore,
			Providers: v1Providers,
			OTPTTL:    app.constants.OtpTTL,
		}
		adminHandler := admin.NewHandler(
			adminSecret,
			apiPepper,
			os.Getenv("ADMIN_EMAIL"),
			os.Getenv("ADMIN_PASSWORD"),
			v1Secrets,
			sandbox,
		)
		v1.secretLookup = adminHandler.LookupSecretHashes
		adminHandler.RegisterRoutes(r)
		r.Handle("/admin/*", web.Handler())
	}

	r.Get("/api/providers", auth(authCreds, wrap(app, handleGetProviders)))
	r.Get("/api/health", wrap(app, handleHealthCheck))
	r.Put("/api/otp/{id}", auth(authCreds, wrap(app, handleSetOTP)))
	r.Post("/api/otp/{id}/status", auth(authCreds, wrap(app, handleCheckOTPStatus)))
	r.Delete("/api/otp/{id}/status", auth(authCreds, wrap(app, handleCheckOTPStatus)))
	r.Post("/api/otp/{id}", auth(authCreds, wrap(app, handleVerifyOTP)))

	r.Get("/otp/{namespace}/{id}", wrap(app, handleOTPView))
	r.Get("/otp/{namespace}/{id}/status", wrap(app, handleGetOTPClosed))
	r.Get("/otp/{namespace}/{id}/address", wrap(app, handleAddressView))
	r.Post("/otp/{namespace}/{id}/address", wrap(app, handleAddressView))
	r.Post("/otp/{namespace}/{id}", wrap(app, handleOTPView))
	r.Get("/static/*", func(w http.ResponseWriter, r *http.Request) {
		app.fs.FileServer().ServeHTTP(w, r)
	})

	// HTTP Server with Slowloris protection & graceful SIGTERM shutdown.
	listenAddr := ko.MustString("app.address")
	if envPort := strings.TrimSpace(os.Getenv("SERVER_PORT")); envPort != "" {
		if strings.Contains(envPort, ":") {
			listenAddr = envPort
		} else {
			listenAddr = "0.0.0.0:" + envPort
		}
	}
	srv := &http.Server{
		Addr:              listenAddr,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       ko.MustDuration("app.server_timeout"),
		WriteTimeout:      ko.MustDuration("app.server_timeout"),
		IdleTimeout:       60 * time.Second,
		Handler:           r,
	}

	go func() {
		app.lo.Info("starting server", "address", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			app.lo.Fatal("couldn't start server", "error", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	<-stop

	app.lo.Info("shutting down gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	_ = auditLogger.Flush()
}
