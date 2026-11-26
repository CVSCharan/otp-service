package security

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

var sensitiveKeys = map[string]struct{}{
	"otp":           {},
	"otp_code":      {},
	"secret":        {},
	"password":      {},
	"authorization": {},
	"api_key":       {},
	"auth_key":      {},
	"pepper":        {},
	"audit_pepper":  {},
	"api_key_pepper": {},
}

// NewLogger creates a production slog.Logger that redacts sensitive fields and masks identifiers.
func NewLogger(levelStr, format string, out io.Writer) *slog.Logger {
	if out == nil {
		out = os.Stdout
	}

	var level slog.Level
	switch strings.ToLower(levelStr) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			key := strings.ToLower(a.Key)
			if _, isSensitive := sensitiveKeys[key]; isSensitive {
				return slog.String(a.Key, "[REDACTED]")
			}
			if key == "identifier" || key == "to" || key == "phone" || key == "email" {
				return slog.String(a.Key, MaskIdentifier(a.Value.String()))
			}
			return a
		},
	}

	if strings.EqualFold(format, "text") {
		return slog.New(slog.NewTextHandler(out, opts))
	}
	return slog.New(slog.NewJSONHandler(out, opts))
}
