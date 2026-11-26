package resend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"time"

	"github.com/knadh/otpgateway/v3/pkg/models"
)

const defaultEndpoint = "https://api.resend.com/emails"

type Config struct {
	APIKey   string `json:"api_key"`
	From     string `json:"from"`
	Endpoint string `json:"endpoint"`
}

// Provider sends Email OTPs over HTTPS via the Resend API (works even when SMTP ports are blocked).
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates a Resend provider from JSON config.
func New(jsonCfg []byte) (models.Provider, error) {
	var cfg Config
	if err := json.Unmarshal(jsonCfg, &cfg); err != nil {
		return nil, fmt.Errorf("invalid resend config: %w", err)
	}
	if cfg.APIKey == "" || cfg.From == "" {
		return nil, errors.New("resend api_key and from are required")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	return &Provider{
		cfg:    cfg,
		client: &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func (p *Provider) ID() string          { return "resend" }
func (p *Provider) ChannelName() string { return "E-mail" }
func (p *Provider) ChannelDesc() string {
	return "We have sent a 6-digit verification code to your email address."
}
func (p *Provider) AddressName() string { return "E-mail" }
func (p *Provider) AddressDesc() string { return "Enter your email address" }
func (p *Provider) MaxAddressLen() int  { return 254 }
func (p *Provider) MaxOTPLen() int      { return 12 }
func (p *Provider) MaxBodyLen() int     { return 65535 }

func (p *Provider) ValidateAddress(to string) error {
	_, err := mail.ParseAddress(to)
	return err
}

func (p *Provider) Push(otp models.OTP, subject string, body []byte) error {
	if subject == "" {
		subject = "Your verification code"
	}
	htmlBody := string(body)
	if htmlBody == "" {
		htmlBody = fmt.Sprintf("<p>Your verification code is: <strong>%s</strong></p><p>This code expires in 5 minutes.</p>", otp.OTP)
	}

	payload := map[string]any{
		"from":    p.cfg.From,
		"to":      []string{otp.To},
		"subject": subject,
		"html":    htmlBody,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.Endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("resend request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend returned status %d", resp.StatusCode)
	}
	return nil
}
