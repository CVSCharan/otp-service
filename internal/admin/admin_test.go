package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis"
	"github.com/go-chi/chi/v5"
	"github.com/knadh/otpgateway/v3/internal/audit"
	redisstore "github.com/knadh/otpgateway/v3/internal/store/redis"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminAPI_CreateAndRotate(t *testing.T) {
	h := NewHandler("super-admin-secret", "pepper", "admin@otp.local", "Admin@123456", map[string]string{}, nil)
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, "/admin/api/v1/apps", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	body := bytes.NewBufferString(`{"namespace":"mobile-app","name":"Mobile"}`)
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/apps", body)
	req.Header.Set("X-Admin-Key", "super-admin-secret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	var created map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.NotEmpty(t, created["secret"])

	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/apps/mobile-app/rotate", nil)
	req.Header.Set("X-Admin-Key", "super-admin-secret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var rotated map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rotated))
	assert.NotEqual(t, created["secret"], rotated["secret"])
}

func TestAdminRBAC_DemoUserAndSandbox(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()

	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	h := NewHandler("super-admin-secret", "pepper", "admin@otp.local", "Admin@123456", map[string]string{}, &SandboxDeps{
		SecRedis: redisstore.NewSecurityExt(rdb),
		OTPTTL:   5 * time.Minute,
	})
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	// 1. Login as demo user
	req := httptest.NewRequest(http.MethodPost, "/admin/api/v1/auth/login",
		bytes.NewBufferString(`{"email":"demo@otp.local","password":"Demo@123456"}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	cookies := rec.Result().Cookies()
	require.NotEmpty(t, cookies)

	// 2. Demo user can read apps
	req = httptest.NewRequest(http.MethodGet, "/admin/api/v1/apps", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// 3. Demo user is FORBIDDEN from creating apps
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/apps", bytes.NewBufferString(`{"namespace":"hack"}`))
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// 4. Demo user CAN use OTP Test Sandbox (send + verify)
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/sandbox/send",
		bytes.NewBufferString(`{"namespace":"sandbox","channel":"sms","identifier":"+919876543210"}`))
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var sendResp map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &sendResp))
	otpID := sendResp["otpId"].(string)
	otpCode := sendResp["sandboxOtpPreview"].(string)

	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/sandbox/verify",
		bytes.NewBufferString(`{"namespace":"sandbox","otpId":"`+otpID+`","otp":"`+otpCode+`"}`))
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"valid":true`)
}

func TestAdminSecurity_PasswordChangeLogsAlertsAndLockout(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()

	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	auditLog := audit.NewAsyncLogger(audit.NoopStore{}, nil, 32)
	defer auditLog.Flush()

	h := NewHandler("super-admin-secret", "pepper", "admin@otp.local", "OldPassword!123", map[string]string{}, &SandboxDeps{
		SecRedis: redisstore.NewSecurityExt(rdb),
		AuditLog: auditLog,
		OTPTTL:   5 * time.Minute,
	})
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	// 1. Login as Super Admin
	req := httptest.NewRequest(http.MethodPost, "/admin/api/v1/auth/login",
		bytes.NewBufferString(`{"email":"admin@otp.local","password":"OldPassword!123"}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	oldCookie := rec.Result().Cookies()[0]

	// 2. Change password -> returns new cookie and revokes old session version
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/auth/password",
		bytes.NewBufferString(`{"currentPassword":"OldPassword!123","newPassword":"NewStrongPass!456"}`))
	req.AddCookie(oldCookie)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	newCookie := rec.Result().Cookies()[0]

	// Old cookie is now revoked
	req = httptest.NewRequest(http.MethodGet, "/admin/api/v1/auth/me", nil)
	req.AddCookie(oldCookie)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// New cookie works for Logs & Alerts
	req = httptest.NewRequest(http.MethodGet, "/admin/api/v1/alerts", nil)
	req.AddCookie(newCookie)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "HighDeliveryFailureRate")

	// 3. Brute-force lockout after 5 failed attempts
	for i := 0; i < 5; i++ {
		req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/auth/login",
			bytes.NewBufferString(`{"email":"admin@otp.local","password":"wrong"}`))
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
	}
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/auth/login",
		bytes.NewBufferString(`{"email":"admin@otp.local","password":"NewStrongPass!456"}`))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
}
