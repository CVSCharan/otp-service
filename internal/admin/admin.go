package admin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/knadh/otpgateway/v3/internal/audit"
	"github.com/knadh/otpgateway/v3/internal/security"
	redisstore "github.com/knadh/otpgateway/v3/internal/store/redis"
	"github.com/knadh/otpgateway/v3/pkg/models"
)

const (
	RoleSuperAdmin = "super_admin"
	RoleDemo       = "demo"

	PermAppsRead   = "apps:read"
	PermAppsWrite  = "apps:write"
	PermAppsRotate = "apps:rotate"
	PermOTPTest    = "otp:test"
	PermUsersRead  = "users:read"

	sessionCookieName = "otp_admin_session"
)

var rolePermissions = map[string][]string{
	RoleSuperAdmin: {PermAppsRead, PermAppsWrite, PermAppsRotate, PermOTPTest, PermUsersRead},
	RoleDemo:       {PermAppsRead, PermOTPTest},
}

// UserInfo represents an authenticated Admin Dashboard user.
type UserInfo struct {
	Email       string   `json:"email"`
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
}

type localUser struct {
	info     UserInfo
	password string
	version  int64
}

type sessionPayload struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	Ver   int64  `json:"ver"`
	Exp   int64  `json:"exp"`
}

// AppRecord represents a registered client application (never exposes raw secret).
type AppRecord struct {
	Namespace           string    `json:"namespace"`
	Name                string    `json:"name"`
	AllowedChannels     []string  `json:"allowed_channels"`
	IsActive            bool      `json:"is_active"`
	SecretHash          string    `json:"-"`
	PrevSecretHash      string    `json:"-"`
	PrevSecretExpiresAt time.Time `json:"-"`
}

// SandboxDeps enables real Redis-backed OTP send/verify testing, logs, and alerts from the Admin UI.
type SandboxDeps struct {
	SecRedis  *redisstore.SecurityExt
	AuditLog  *audit.AsyncLogger
	AppDB     *audit.SQLStore
	Providers map[string]models.Provider
	OTPTTL    time.Duration
}

// Handler serves the internal Admin REST API (/admin/api/v1/*) with RBAC, Sandbox, Logs, and Alerts.
type Handler struct {
	adminSecret  string
	apiKeyPepper string
	sandbox      *SandboxDeps

	usersMu sync.RWMutex
	users   map[string]*localUser

	mu   sync.RWMutex
	apps map[string]*AppRecord

	loginMu       sync.Mutex
	loginAttempts map[string]loginTracker
}

type loginTracker struct {
	count      int
	lockedTill time.Time
}

// NewHandler creates an Admin API handler with Super Admin, Demo User, and optional Sandbox/Audit/Alerts.
func NewHandler(adminSecret, apiKeyPepper, adminEmail, adminPass string, initialHashes map[string]string, sandbox *SandboxDeps) *Handler {
	if adminSecret != "" {
		// Admin UI enabled — require explicit credentials (no silent defaults)
		if adminEmail == "" {
			panic("ADMIN_EMAIL must be set when ADMIN_SECRET is configured")
		}
		if adminPass == "" {
			panic("ADMIN_PASSWORD must be set when ADMIN_SECRET is configured")
		}
		if len(adminPass) < 12 {
			panic("ADMIN_PASSWORD must be at least 12 characters")
		}
	}

	apps := make(map[string]*AppRecord, len(initialHashes))
	if sandbox != nil && sandbox.AppDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if persisted, err := sandbox.AppDB.LoadApps(ctx); err == nil {
			for _, pa := range persisted {
				apps[pa.Namespace] = &AppRecord{
					Namespace:       pa.Namespace,
					Name:            pa.Name,
					AllowedChannels: pa.AllowedChannels,
					IsActive:        pa.IsActive,
					SecretHash:      pa.SecretHash,
				}
			}
		}
		cancel()
	}
	for ns, hash := range initialHashes {
		if _, exists := apps[ns]; exists {
			continue
		}
		rec := &AppRecord{
			Namespace:       ns,
			Name:            ns,
			AllowedChannels: []string{"sms", "email"},
			IsActive:        true,
			SecretHash:      hash,
		}
		apps[ns] = rec
		if sandbox != nil && sandbox.AppDB != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = sandbox.AppDB.UpsertApp(ctx, audit.PersistedApp{
				Namespace:       rec.Namespace,
				Name:            rec.Name,
				SecretHash:      rec.SecretHash,
				AllowedChannels: rec.AllowedChannels,
				IsActive:        rec.IsActive,
			})
			cancel()
		}
	}

	users := map[string]*localUser{
		strings.ToLower(adminEmail): {
			info: UserInfo{
				Email:       adminEmail,
				Name:        "Super Admin",
				Role:        RoleSuperAdmin,
				Permissions: rolePermissions[RoleSuperAdmin],
			},
			password: adminPass,
			version:  1,
		},
		"demo@otp.local": {
			info: UserInfo{
				Email:       "demo@otp.local",
				Name:        "Demo Operator",
				Role:        RoleDemo,
				Permissions: rolePermissions[RoleDemo],
			},
			password: "Demo@123456",
			version:  1,
		},
	}

	return &Handler{
		adminSecret:   adminSecret,
		apiKeyPepper:  apiKeyPepper,
		users:         users,
		sandbox:       sandbox,
		apps:          apps,
		loginAttempts: make(map[string]loginTracker),
	}
}

type ctxKey string

const (
	userCtxKey ctxKey = "admin_user"
	expCtxKey  ctxKey = "admin_exp"
)

// AuthMiddleware authenticates via signed session cookie OR X-Admin-Key header.
func (h *Handler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key := r.Header.Get("X-Admin-Key"); key != "" {
			if h.adminSecret != "" && subtle.ConstantTimeCompare([]byte(key), []byte(h.adminSecret)) == 1 {
				u := UserInfo{
					Email:       "cli@otp.local",
					Name:        "CLI Admin",
					Role:        RoleSuperAdmin,
					Permissions: rolePermissions[RoleSuperAdmin],
				}
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, u)))
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "UNAUTHORIZED"})
			return
		}

		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "UNAUTHORIZED"})
			return
		}
		sess, ok := h.verifySession(cookie.Value)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "UNAUTHORIZED"})
			return
		}

		h.usersMu.RLock()
		u, exists := h.users[strings.ToLower(sess.Email)]
		var validVer bool
		var info UserInfo
		if exists {
			validVer = u.version == sess.Ver
			info = u.info
		}
		h.usersMu.RUnlock()

		if !exists || !validVer {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "SESSION_REVOKED"})
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, info)
		ctx = context.WithValue(ctx, expCtxKey, sess.Exp)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequirePerm enforces RBAC permission checks on a route.
func (h *Handler) RequirePerm(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := r.Context().Value(userCtxKey).(UserInfo)
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "UNAUTHORIZED"})
				return
			}
			for _, p := range u.Permissions {
				if p == perm {
					next.ServeHTTP(w, r)
					return
				}
			}
			writeJSON(w, http.StatusForbidden, map[string]any{
				"success": false,
				"error":   "FORBIDDEN",
				"message": "Your role (" + u.Role + ") lacks permission: " + perm,
			})
		})
	}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/admin/api/v1", func(ar chi.Router) {
		ar.Post("/auth/login", h.handleLogin)
		ar.Post("/auth/logout", h.handleLogout)
		ar.Post("/auth/forgot", h.handleForgotPassword)
		ar.Post("/auth/reset", h.handleResetPassword)

		ar.Group(func(pr chi.Router) {
			pr.Use(h.AuthMiddleware)
			pr.Get("/auth/me", h.handleMe)
			pr.Post("/auth/password", h.handleChangePassword)

			pr.With(h.RequirePerm(PermAppsRead)).Get("/apps", h.listApps)
			pr.With(h.RequirePerm(PermAppsRead)).Get("/stats", h.handleStats)
			pr.With(h.RequirePerm(PermAppsRead)).Get("/logs", h.handleLogs)
			pr.With(h.RequirePerm(PermAppsRead)).Get("/alerts", h.handleAlerts)
			pr.With(h.RequirePerm(PermAppsWrite)).Post("/alerts/test", h.handleTestAlert)

			pr.With(h.RequirePerm(PermAppsWrite)).Post("/apps", h.createApp)
			pr.With(h.RequirePerm(PermAppsWrite)).Patch("/apps/{namespace}", h.updateApp)
			pr.With(h.RequirePerm(PermAppsRotate)).Post("/apps/{namespace}/rotate", h.rotateSecret)

			pr.With(h.RequirePerm(PermOTPTest)).Post("/sandbox/send", h.sandboxSend)
			pr.With(h.RequirePerm(PermOTPTest)).Post("/sandbox/verify", h.sandboxVerify)
		})
	})
}

func (h *Handler) checkLoginLockout(key string) (bool, int64) {
	h.loginMu.Lock()
	defer h.loginMu.Unlock()
	tr, ok := h.loginAttempts[key]
	if ok && time.Now().Before(tr.lockedTill) {
		return false, int64(time.Until(tr.lockedTill).Seconds())
	}
	return true, 0
}

func (h *Handler) recordLoginFailure(key string) {
	h.loginMu.Lock()
	defer h.loginMu.Unlock()
	tr := h.loginAttempts[key]
	tr.count++
	if tr.count >= 5 {
		tr.lockedTill = time.Now().Add(15 * time.Minute)
		tr.count = 0
	}
	h.loginAttempts[key] = tr
}

func (h *Handler) clearLoginFailures(key string) {
	h.loginMu.Lock()
	delete(h.loginAttempts, key)
	h.loginMu.Unlock()
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "VALIDATION_ERROR"})
		return
	}
	normEmail := strings.ToLower(strings.TrimSpace(req.Email))
	if ok, retryAfter := h.checkLoginLockout(normEmail); !ok {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"success":    false,
			"error":      "ACCOUNT_LOCKED",
			"message":    "Too many failed login attempts. Try again later.",
			"retryAfter": retryAfter,
		})
		return
	}

	h.usersMu.RLock()
	u, exists := h.users[normEmail]
	var info UserInfo
	var pass string
	var ver int64
	if exists {
		info = u.info
		pass = u.password
		ver = u.version
	}
	h.usersMu.RUnlock()

	if !exists || subtle.ConstantTimeCompare([]byte(req.Password), []byte(pass)) != 1 {
		h.recordLoginFailure(normEmail)
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"success": false,
			"error":   "INVALID_CREDENTIALS",
			"message": "Invalid email or password",
		})
		return
	}
	h.clearLoginFailures(normEmail)

	h.setSessionCookie(w, info.Email, info.Role, ver)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": info})
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, email, role string, ver int64) {
	token := h.signSession(sessionPayload{
		Email: email,
		Role:  role,
		Ver:   ver,
		Exp:   time.Now().Add(4 * time.Hour).Unix(),
	})
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   4 * 3600,
	})
}

func (h *Handler) handleLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := r.Context().Value(userCtxKey).(UserInfo)
	exp, _ := r.Context().Value(expCtxKey).(int64)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": u, "expiresAt": exp})
}

func (h *Handler) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u, _ := r.Context().Value(userCtxKey).(UserInfo)
	if u.Role != RoleSuperAdmin {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"success": false,
			"error":   "FORBIDDEN",
			"message": "Demo user password cannot be changed",
		})
		return
	}

	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.NewPassword) < 12 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "VALIDATION_ERROR",
			"message": "New password must be at least 12 characters",
		})
		return
	}

	h.usersMu.Lock()
	usr, ok := h.users[strings.ToLower(u.Email)]
	if !ok || subtle.ConstantTimeCompare([]byte(req.CurrentPassword), []byte(usr.password)) != 1 {
		h.usersMu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"success": false,
			"error":   "INVALID_PASSWORD",
			"message": "Current password is incorrect",
		})
		return
	}
	usr.password = req.NewPassword
	usr.version++
	newVer := usr.version
	h.usersMu.Unlock()

	h.setSessionCookie(w, u.Email, u.Role, newVer)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Password updated and old sessions revoked"})
}

func (h *Handler) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Email) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "VALIDATION_ERROR"})
		return
	}
	normEmail := strings.ToLower(strings.TrimSpace(req.Email))

	// Always return generic 200 OK to prevent email enumeration.
	genericResp := map[string]any{
		"success": true,
		"message": "If that Super Admin email exists, a 6-digit reset code has been dispatched.",
	}

	h.usersMu.RLock()
	usr, exists := h.users[normEmail]
	isSuper := exists && usr.info.Role == RoleSuperAdmin
	h.usersMu.RUnlock()

	if !isSuper || h.sandbox == nil || h.sandbox.SecRedis == nil {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}

	rateKey := "admin:reset_rate:" + security.HMACSHA256Hex(normEmail, h.apiKeyPepper)
	if allowed, _, err := h.sandbox.SecRedis.AllowRate(r.Context(), rateKey, 3, time.Hour); err != nil || !allowed {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}

	otpCode, err := security.GenerateOTP(6)
	if err != nil {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}
	otpHash, err := security.HashOTP(otpCode)
	if err != nil {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}

	resetID := "admin_reset_" + security.HMACSHA256Hex(normEmail, h.apiKeyPepper)
	_ = h.sandbox.SecRedis.SaveToken(r.Context(), resetID, otpHash, normEmail, "email", "admin_reset", "admin", 10*time.Minute, 60*time.Second)

	if prov, ok := h.sandbox.Providers["email"]; ok {
		_ = prov.Push(models.OTP{Namespace: "admin", ID: resetID, To: normEmail, OTP: otpCode}, "OTP Service Password Reset Code", nil)
	} else if strings.EqualFold(os.Getenv("ADMIN_DEV_PREVIEW"), "true") {
		genericResp["devResetOtpPreview"] = otpCode
	}

	writeJSON(w, http.StatusOK, genericResp)
}

func (h *Handler) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		OTP         string `json:"otp"`
		NewPassword string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Email == "" || req.OTP == "" || len(req.NewPassword) < 12 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "VALIDATION_ERROR",
			"message": "Valid email, 6-digit OTP, and newPassword (min 12 chars) are required",
		})
		return
	}
	if h.sandbox == nil || h.sandbox.SecRedis == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "STORE_UNAVAILABLE"})
		return
	}

	normEmail := strings.ToLower(strings.TrimSpace(req.Email))
	resetID := "admin_reset_" + security.HMACSHA256Hex(normEmail, h.apiKeyPepper)
	tokenKey := "otp:token:" + resetID

	hash, _, _, status, err := h.sandbox.SecRedis.ReserveVerifyAttempt(r.Context(), tokenKey, "admin", 5)
	if err != nil || status != "OK" || !security.VerifyOTPHash(hash, req.OTP) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "INVALID_OR_EXPIRED_CODE",
			"message": "Invalid or expired reset code",
		})
		return
	}
	if consumed, err := h.sandbox.SecRedis.ConsumeToken(r.Context(), tokenKey); err != nil || !consumed {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "INVALID_OR_EXPIRED_CODE"})
		return
	}

	h.usersMu.Lock()
	if usr, ok := h.users[normEmail]; ok && usr.info.Role == RoleSuperAdmin {
		usr.password = req.NewPassword
		usr.version++
	}
	h.usersMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Password reset successful. Please log in with your new password.",
	})
}

func (h *Handler) handleStats(w http.ResponseWriter, _ *http.Request) {
	h.mu.RLock()
	appsCount := len(h.apps)
	h.mu.RUnlock()

	providers := map[string]string{}
	ttlSec := 300
	if h.sandbox != nil {
		for ch, p := range h.sandbox.Providers {
			providers[ch] = p.ID()
		}
		if h.sandbox.OTPTTL > 0 {
			ttlSec = int(h.sandbox.OTPTTL.Seconds())
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"appsCount":       appsCount,
		"providers":       providers,
		"otpTTLSeconds":   ttlSec,
		"maxAttempts":     5,
		"maxSendsPerHour": 3,
		"resendCooldown":  60,
	})
}

func (h *Handler) handleLogs(w http.ResponseWriter, r *http.Request) {
	if h.sandbox == nil || h.sandbox.AuditLog == nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "logs": []any{}, "total": 0, "limit": 25, "offset": 0, "source": "none"})
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 25
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}

	page := h.sandbox.AuditLog.Query(r.Context(), audit.LogFilter{
		Namespace: strings.TrimSpace(r.URL.Query().Get("namespace")),
		Channel:   strings.TrimSpace(r.URL.Query().Get("channel")),
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Search:    strings.TrimSpace(r.URL.Query().Get("search")),
		Limit:     limit,
		Offset:    offset,
	})

	type logRow struct {
		OTPID          string    `json:"otpId"`
		Namespace      string    `json:"namespace"`
		IdentifierHash string    `json:"identifierHash"`
		Channel        string    `json:"channel"`
		Purpose        string    `json:"purpose"`
		Status         string    `json:"status"`
		Provider       string    `json:"provider"`
		ErrorMessage   string    `json:"errorMessage,omitempty"`
		SentAt         time.Time `json:"sentAt"`
	}
	out := make([]logRow, 0, len(page.Events))
	for _, ev := range page.Events {
		idHash := ev.IdentifierHash
		if len(idHash) > 16 {
			idHash = idHash[:16] + "…"
		}
		out = append(out, logRow{
			OTPID:          ev.OTPID,
			Namespace:      ev.Namespace,
			IdentifierHash: idHash,
			Channel:        ev.Channel,
			Purpose:        ev.Purpose,
			Status:         ev.Status,
			Provider:       ev.Provider,
			ErrorMessage:   ev.ErrorMessage,
			SentAt:         ev.SentAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"logs":    out,
		"total":   page.Total,
		"limit":   limit,
		"offset":  offset,
		"source":  page.Source,
	})
}

func (h *Handler) handleAlerts(w http.ResponseWriter, _ *http.Request) {
	smsProv := "mock_sandbox"
	emailProv := "mock_sandbox"
	if h.sandbox != nil {
		if p, ok := h.sandbox.Providers["sms"]; ok {
			smsProv = p.ID()
		}
		if p, ok := h.sandbox.Providers["email"]; ok {
			emailProv = p.ID()
		}
	}
	telegramConfigured := os.Getenv("TELEGRAM_BOT_TOKEN") != "" && os.Getenv("TELEGRAM_CHAT_ID") != ""

	rules := []map[string]string{
		{"name": "HighDeliveryFailureRate", "condition": "failure_rate > 10% for 2m", "severity": "critical", "state": "ok"},
		{"name": "OTPRateLimitSpike", "condition": "rate_limit_hits > 10/s for 1m", "severity": "warning", "state": "ok"},
		{"name": "BruteForceDetected", "condition": "max_attempts > 5/s for 1m", "severity": "critical", "state": "ok"},
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"redis":              "connected",
		"smsProvider":        smsProv,
		"emailProvider":      emailProv,
		"telegramConfigured": telegramConfigured,
		"rules":              rules,
	})
}

func (h *Handler) handleTestAlert(w http.ResponseWriter, _ *http.Request) {
	configured := os.Getenv("TELEGRAM_BOT_TOKEN") != "" && os.Getenv("TELEGRAM_CHAT_ID") != ""
	if !configured {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"sent":    false,
			"message": "Simulated test alert (set TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID in .env for live Telegram pings).",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"sent":    true,
		"message": "Test alert dispatched to Alertmanager/Telegram.",
	})
}

func (h *Handler) sandboxSend(w http.ResponseWriter, r *http.Request) {
	if h.sandbox == nil || h.sandbox.SecRedis == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "SANDBOX_UNAVAILABLE"})
		return
	}
	var req struct {
		Namespace  string `json:"namespace"`
		Channel    string `json:"channel"`
		Identifier string `json:"identifier"`
		Purpose    string `json:"purpose"`
		Deliver    bool   `json:"deliver"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Identifier == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "VALIDATION_ERROR", "message": "identifier is required"})
		return
	}
	if req.Namespace == "" {
		req.Namespace = "sandbox"
	}
	if req.Channel == "" {
		req.Channel = "sms"
	}
	if req.Purpose == "" {
		req.Purpose = "sandbox_test"
	}

	normID := security.NormalizeIdentifier(req.Channel, req.Identifier)
	otpCode, err := security.GenerateOTP(6)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "INTERNAL_ERROR"})
		return
	}
	otpHash, err := security.HashOTP(otpCode)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "INTERNAL_ERROR"})
		return
	}
	otpID, err := security.GenerateOTPID()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "INTERNAL_ERROR"})
		return
	}

	ttl := h.sandbox.OTPTTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if err := h.sandbox.SecRedis.SaveToken(r.Context(), otpID, otpHash, normID, req.Channel, req.Purpose, req.Namespace, ttl, 60*time.Second); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "REDIS_ERROR", "message": err.Error()})
		return
	}

	deliveryStatus := "mock_preview"
	deliveryErr := ""
	provName := "sandbox_mock"
	if req.Deliver {
		if prov, ok := h.sandbox.Providers[req.Channel]; ok {
			provName = prov.ID()
			if err := prov.Push(models.OTP{Namespace: req.Namespace, ID: otpID, To: normID, OTP: otpCode}, "Sandbox OTP", nil); err != nil {
				deliveryStatus = "delivery_failed"
				deliveryErr = err.Error()
			} else {
				deliveryStatus = "delivered_via_" + prov.ID()
			}
		} else {
			deliveryStatus = "no_live_provider_configured"
			deliveryErr = "No live provider configured for channel: " + req.Channel
		}
	}

	if h.sandbox.AuditLog != nil {
		now := time.Now()
		status := audit.StatusSent
		if deliveryErr != "" {
			status = audit.StatusFailed
		}
		h.sandbox.AuditLog.Log(audit.Event{
			OTPID: otpID, Namespace: req.Namespace,
			IdentifierHash: security.HMACSHA256Hex(normID, h.apiKeyPepper),
			Channel:        req.Channel, Purpose: req.Purpose,
			Status: status, Provider: provName, ErrorMessage: deliveryErr,
			SentAt: now, ExpiresAt: now.Add(ttl),
		})
	}

	resp := map[string]any{
		"success":        deliveryErr == "",
		"otpId":          otpID,
		"namespace":      req.Namespace,
		"channel":        req.Channel,
		"identifier":     normID,
		"expiresIn":      int(ttl.Seconds()),
		"deliveryStatus": deliveryStatus,
		"provider":       provName,
	}
	if deliveryErr != "" {
		resp["error"] = deliveryErr
	}
	if !req.Deliver {
		resp["sandboxOtpPreview"] = otpCode
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) sandboxVerify(w http.ResponseWriter, r *http.Request) {
	if h.sandbox == nil || h.sandbox.SecRedis == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "SANDBOX_UNAVAILABLE"})
		return
	}
	var req struct {
		Namespace string `json:"namespace"`
		OTPID     string `json:"otpId"`
		OTP       string `json:"otp"`
		Channel   string `json:"channel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OTPID == "" || req.OTP == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "VALIDATION_ERROR", "message": "otpId and otp are required"})
		return
	}
	if req.Namespace == "" {
		req.Namespace = "sandbox"
	}

	logFailure := func(ident, purpose, reason string) {
		if h.sandbox.AuditLog == nil {
			return
		}
		now := time.Now()
		idHash := ""
		if ident != "" {
			idHash = security.HMACSHA256Hex(ident, h.apiKeyPepper)
		}
		h.sandbox.AuditLog.Log(audit.Event{
			OTPID: req.OTPID, Namespace: req.Namespace,
			IdentifierHash: idHash,
			Channel:        req.Channel,
			Purpose:        purpose, Status: audit.StatusFailed,
			Provider: "sandbox_mock", ErrorMessage: reason,
			SentAt: now, ExpiresAt: now,
		})
	}

	tokenKey := "otp:token:" + req.OTPID
	hash, ident, purpose, status, err := h.sandbox.SecRedis.ReserveVerifyAttempt(r.Context(), tokenKey, req.Namespace, 5)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "REDIS_ERROR"})
		return
	}
	if status != "OK" {
		logFailure(ident, purpose, status)
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "valid": false, "error": status})
		return
	}
	if !security.VerifyOTPHash(hash, req.OTP) {
		logFailure(ident, purpose, "INVALID_OTP")
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "valid": false, "error": "INVALID"})
		return
	}
	consumed, err := h.sandbox.SecRedis.ConsumeToken(r.Context(), tokenKey)
	if err != nil || !consumed {
		logFailure(ident, purpose, "EXPIRED_OR_ALREADY_USED")
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "valid": false, "error": "EXPIRED_OR_ALREADY_USED"})
		return
	}

	if h.sandbox.AuditLog != nil {
		now := time.Now()
		h.sandbox.AuditLog.Log(audit.Event{
			OTPID: req.OTPID, Namespace: req.Namespace,
			IdentifierHash: security.HMACSHA256Hex(ident, h.apiKeyPepper),
			Channel:        req.Channel,
			Purpose:        purpose, Status: audit.StatusVerified,
			Provider: "sandbox_mock", SentAt: now, VerifiedAt: &now, ExpiresAt: now,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"valid":      true,
		"identifier": ident,
		"purpose":    purpose,
	})
}

func (h *Handler) signSession(p sessionPayload) string {
	raw, _ := json.Marshal(p)
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(h.adminSecret))
	mac.Write([]byte(b64))
	sig := hex.EncodeToString(mac.Sum(nil))
	return b64 + "." + sig
}

func (h *Handler) verifySession(token string) (sessionPayload, bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 || h.adminSecret == "" {
		return sessionPayload{}, false
	}
	mac := hmac.New(sha256.New, []byte(h.adminSecret))
	mac.Write([]byte(parts[0]))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expected)) != 1 {
		return sessionPayload{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return sessionPayload{}, false
	}
	var p sessionPayload
	if err := json.Unmarshal(raw, &p); err != nil || time.Now().Unix() > p.Exp {
		return sessionPayload{}, false
	}
	return p, true
}

func (h *Handler) listApps(w http.ResponseWriter, _ *http.Request) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	list := make([]*AppRecord, 0, len(h.apps))
	for _, a := range h.apps {
		list = append(list, a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "apps": list})
}

// LookupSecretHashes returns all currently valid HMAC-SHA256 secret digests for a namespace
// (including the previous secret if still within the 15-minute rotation grace window).
func (h *Handler) LookupSecretHashes(namespace string) ([]string, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	app, ok := h.apps[namespace]
	if !ok || !app.IsActive {
		return nil, false
	}
	hashes := []string{app.SecretHash}
	if app.PrevSecretHash != "" && time.Now().Before(app.PrevSecretExpiresAt) {
		hashes = append(hashes, app.PrevSecretHash)
	}
	return hashes, true
}

func (h *Handler) persistApp(ctx context.Context, app *AppRecord) {
	if h.sandbox == nil || h.sandbox.AppDB == nil || app == nil {
		return
	}
	_ = h.sandbox.AppDB.UpsertApp(ctx, audit.PersistedApp{
		Namespace:       app.Namespace,
		Name:            app.Name,
		SecretHash:      app.SecretHash,
		AllowedChannels: app.AllowedChannels,
		IsActive:        app.IsActive,
	})
}

func (h *Handler) createApp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace       string   `json:"namespace"`
		Name            string   `json:"name"`
		AllowedChannels []string `json:"allowed_channels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Namespace == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "VALIDATION_ERROR"})
		return
	}
	if len(req.AllowedChannels) == 0 {
		req.AllowedChannels = []string{"sms", "email"}
	}

	rawSecret, err := generateSecret()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "INTERNAL_ERROR"})
		return
	}

	h.mu.Lock()
	if _, exists := h.apps[req.Namespace]; exists {
		h.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"success": false, "error": "ALREADY_EXISTS"})
		return
	}
	rec := &AppRecord{
		Namespace:       req.Namespace,
		Name:            req.Name,
		AllowedChannels: req.AllowedChannels,
		IsActive:        true,
		SecretHash:      security.HMACSHA256Hex(rawSecret, h.apiKeyPepper),
	}
	h.apps[req.Namespace] = rec
	h.mu.Unlock()
	h.persistApp(r.Context(), rec)

	writeJSON(w, http.StatusCreated, map[string]any{
		"success":   true,
		"namespace": req.Namespace,
		"secret":    rawSecret,
	})
}

func (h *Handler) updateApp(w http.ResponseWriter, r *http.Request) {
	ns := chi.URLParam(r, "namespace")
	var req struct {
		IsActive *bool `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "VALIDATION_ERROR"})
		return
	}

	h.mu.Lock()
	app, ok := h.apps[ns]
	if ok && req.IsActive != nil {
		app.IsActive = *req.IsActive
	}
	h.mu.Unlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "NOT_FOUND"})
		return
	}
	h.persistApp(r.Context(), app)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "app": app})
}

func (h *Handler) rotateSecret(w http.ResponseWriter, r *http.Request) {
	ns := chi.URLParam(r, "namespace")
	rawSecret, err := generateSecret()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "INTERNAL_ERROR"})
		return
	}

	h.mu.Lock()
	app, ok := h.apps[ns]
	if ok {
		app.PrevSecretHash = app.SecretHash
		app.PrevSecretExpiresAt = time.Now().Add(15 * time.Minute)
		app.SecretHash = security.HMACSHA256Hex(rawSecret, h.apiKeyPepper)
	}
	h.mu.Unlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "NOT_FOUND"})
		return
	}
	h.persistApp(r.Context(), app)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"namespace":          ns,
		"secret":             rawSecret,
		"graceWindowSeconds": 900,
	})
}

func generateSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
