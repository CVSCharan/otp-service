package security

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateOTP(t *testing.T) {
	otp, err := GenerateOTP(6)
	require.NoError(t, err)
	assert.Len(t, otp, 6)

	_, err = GenerateOTP(0)
	assert.Error(t, err)
}

func TestGenerateOTPID(t *testing.T) {
	id1, err := GenerateOTPID()
	require.NoError(t, err)
	id2, err := GenerateOTPID()
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(id1, "otp_"))
	assert.GreaterOrEqual(t, len(id1), 26)
	assert.NotEqual(t, id1, id2)
}

func TestHashAndVerifyOTP(t *testing.T) {
	hash, err := HashOTP("042917")
	require.NoError(t, err)
	assert.True(t, VerifyOTPHash(hash, "042917"))
	assert.False(t, VerifyOTPHash(hash, "999999"))
}

func TestHMAC(t *testing.T) {
	pepper := "super-secret-pepper-32-bytes-long!"
	digest := HMACSHA256Hex("+919876543210", pepper)
	assert.True(t, VerifyHMAC(digest, "+919876543210", pepper))
	assert.False(t, VerifyHMAC(digest, "+919876543211", pepper))
	assert.False(t, VerifyHMAC(digest, "+919876543210", "wrong-pepper"))
}

func TestValidateCountry(t *testing.T) {
	assert.NoError(t, ValidateCountry("+919876543210", []string{"IN"}))
	assert.ErrorIs(t, ValidateCountry("+14155552671", []string{"IN"}), ErrCountryNotAllowed)
	assert.NoError(t, ValidateCountry("+14155552671", nil))
	assert.ErrorIs(t, ValidateCountry("9876543210", []string{"IN"}), ErrInvalidPhone)
}

func TestLoggerRedaction(t *testing.T) {
	var buf bytes.Buffer
	log := NewLogger("info", "json", &buf)
	log.Info("otp.sent",
		"otp", "123456",
		"secret", "my-api-secret",
		"identifier", "+919876543210",
		"to", "user@example.com",
	)
	out := buf.String()
	assert.NotContains(t, out, "123456")
	assert.NotContains(t, out, "my-api-secret")
	assert.NotContains(t, out, "+919876543210")
	assert.Contains(t, out, "[REDACTED]")
	assert.Contains(t, out, "3210")
	assert.Contains(t, out, "u***@example.com")
}
