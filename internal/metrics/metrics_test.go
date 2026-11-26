package metrics

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRegistryExposition(t *testing.T) {
	reg := NewRegistry()
	reg.IncSend("app-a", "sms", "sent")
	reg.IncVerify("app-a", "sms", "valid")
	reg.IncRateLimit("app-a", "sms")
	reg.ObserveDelivery("app-a", "sms", "fast2sms", 250*time.Millisecond)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	reg.Handler()(rec, req)

	body := rec.Body.String()
	assert.Contains(t, body, `otp_sends_total{namespace="app-a",channel="sms",status="sent"} 1`)
	assert.Contains(t, body, `otp_verifications_total{namespace="app-a",channel="sms",result="valid"} 1`)
	assert.Contains(t, body, `otp_rate_limit_hits_total{namespace="app-a",channel="sms"} 1`)
	assert.Contains(t, body, `otp_delivery_duration_seconds_count{namespace="app-a",channel="sms",provider="fast2sms"} 1`)
}
