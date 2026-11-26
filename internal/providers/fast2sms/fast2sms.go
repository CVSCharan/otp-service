package fast2sms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knadh/otpgateway/v3/pkg/models"
)

const defaultEndpoint = "https://www.fast2sms.com/dev/bulkV2"

type Config struct {
	APIKey     string `json:"api_key"`
	SenderID   string `json:"sender_id"`
	Route      string `json:"route"`
	TemplateID string `json:"template_id"`
	Endpoint   string `json:"endpoint"`
}

// Provider sends SMS OTPs via the Fast2SMS DLT API.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates a Fast2SMS provider from JSON config.
func New(jsonCfg []byte) (models.Provider, error) {
	var cfg Config
	if err := json.Unmarshal(jsonCfg, &cfg); err != nil {
		return nil, fmt.Errorf("invalid fast2sms config: %w", err)
	}
	if cfg.APIKey == "" {
		return nil, errors.New("fast2sms api_key is required")
	}
	if cfg.Route == "" {
		cfg.Route = "dlt"
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	return &Provider{
		cfg:    cfg,
		client: &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func (p *Provider) ID() string          { return "fast2sms" }
func (p *Provider) ChannelName() string { return "SMS" }
func (p *Provider) ChannelDesc() string {
	return "We have sent a 6-digit verification code to your mobile number."
}
func (p *Provider) AddressName() string { return "Phone number" }
func (p *Provider) AddressDesc() string { return "Enter your phone number in E.164 format (e.g. +919876543210)" }
func (p *Provider) MaxAddressLen() int  { return 16 }
func (p *Provider) MaxOTPLen() int      { return 12 }
func (p *Provider) MaxBodyLen() int     { return 160 }

func (p *Provider) ValidateAddress(to string) error {
	if !strings.HasPrefix(to, "+") || len(to) < 8 || len(to) > 16 {
		return errors.New("invalid E.164 phone number")
	}
	return nil
}

func (p *Provider) Push(otp models.OTP, _ string, _ []byte) error {
	number := strings.TrimPrefix(otp.To, "+")
	if strings.HasPrefix(number, "91") && len(number) == 12 {
		number = strings.TrimPrefix(number, "91")
	}

	params := url.Values{}
	params.Set("authorization", p.cfg.APIKey)
	params.Set("route", p.cfg.Route)
	params.Set("sender_id", p.cfg.SenderID)
	params.Set("message", p.cfg.TemplateID)
	params.Set("variables_values", otp.OTP)
	params.Set("flash", "0")
	params.Set("numbers", number)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.Endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("fast2sms request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("fast2sms returned status %d", resp.StatusCode)
	}
	return nil
}
