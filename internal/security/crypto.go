package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const (
	// OTPHashCost is the bcrypt cost factor used for short-lived OTP codes.
	OTPHashCost = 10
)

var (
	ErrCountryNotAllowed = errors.New("destination country code is not in allowed_countries")
	ErrInvalidPhone      = errors.New("phone number must be in E.164 format (e.g. +919876543210)")
)

// GenerateOTP returns a cryptographically random numeric OTP of the requested length
// across the full 0..10^length-1 keyspace (preserving leading zeros).
func GenerateOTP(length int) (string, error) {
	if length <= 0 || length > 12 {
		return "", fmt.Errorf("invalid OTP length %d: must be 1..12", length)
	}
	maxVal := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(length)), nil)
	n, err := rand.Int(rand.Reader, maxVal)
	if err != nil {
		return "", fmt.Errorf("failed to generate random OTP: %w", err)
	}
	return fmt.Sprintf("%0*d", length, n.Int64()), nil
}

// GenerateOTPID returns an opaque, URL-safe token ID with 128 bits of CSPRNG entropy.
func GenerateOTPID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate otpId: %w", err)
	}
	return "otp_" + base64.RawURLEncoding.EncodeToString(b), nil
}

// HashOTP hashes an OTP code using bcrypt before storing in Redis.
func HashOTP(otp string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(otp), OTPHashCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash OTP: %w", err)
	}
	return string(hash), nil
}

// VerifyOTPHash compares a submitted OTP against a stored bcrypt hash in constant time.
func VerifyOTPHash(hash, otp string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(otp)) == nil
}

// HMACSHA256Hex computes a keyed HMAC-SHA256 hex digest using an external secret pepper.
func HMACSHA256Hex(value, pepper string) string {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMAC verifies a raw value against a stored HMAC-SHA256 hex digest in constant time.
func VerifyHMAC(expectedHex, rawValue, pepper string) bool {
	expected, err := hex.DecodeString(expectedHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(rawValue))
	actual := mac.Sum(nil)
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

// NormalizeIdentifier canonicalizes phone numbers and emails before hashing or rate limiting.
func NormalizeIdentifier(channel, identifier string) string {
	trimmed := strings.TrimSpace(identifier)
	if strings.EqualFold(channel, "email") {
		return strings.ToLower(trimmed)
	}
	// Strip spaces/dashes from phone numbers while preserving leading '+'.
	replacer := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "")
	return replacer.Replace(trimmed)
}

// ValidateCountry checks an E.164 phone number against an allowlist of ISO country codes
// (currently supports IN -> +91, US/CA -> +1, UK -> +44, AE -> +971, SG -> +65, AU -> +61).
// An empty allowlist allows all E.164 numbers.
func ValidateCountry(phone string, allowedCountries []string) error {
	if !strings.HasPrefix(phone, "+") || len(phone) < 8 || len(phone) > 16 {
		return ErrInvalidPhone
	}
	if len(allowedCountries) == 0 {
		return nil
	}

	prefixes := map[string]string{
		"IN": "+91",
		"US": "+1",
		"CA": "+1",
		"GB": "+44",
		"UK": "+44",
		"AE": "+971",
		"SG": "+65",
		"AU": "+61",
	}

	for _, country := range allowedCountries {
		c := strings.ToUpper(strings.TrimSpace(country))
		if p, ok := prefixes[c]; ok && strings.HasPrefix(phone, p) {
			return nil
		}
	}
	return ErrCountryNotAllowed
}

// MaskIdentifier masks phone numbers and email addresses for safe structured logging.
func MaskIdentifier(identifier string) string {
	if strings.Contains(identifier, "@") {
		parts := strings.SplitN(identifier, "@", 2)
		local, domain := parts[0], parts[1]
		if len(local) <= 1 {
			return "*@" + domain
		}
		return local[:1] + "***@" + domain
	}
	if len(identifier) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(identifier)-4) + identifier[len(identifier)-4:]
}
