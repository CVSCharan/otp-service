package msg91

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/knadh/otpgateway/v3/pkg/models"
)

const defaultEndpoint = "https://control.msg91.com/api/v5/otp"

type Config struct {
	AuthKey    string `json:"auth_key"`
	TemplateID string `json:"template_id"`
	SenderID   string `json:"sender_id"`
	Endpoint   string `json:"endpoint"`
}

// Provider sends SMS OTPs via the MSG91 v5 OTP API.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates a MSG91 provider from JSON config.
func New(jsonCfg []byte) (models.Provider, error) {
	var cfg Config
	if err := json.Unmarshal(jsonCfg, &cfg); err != nil {
		return nil, fmt.Errorf("invalid msg91 config: %w", err)
	}
	if cfg.AuthKey == "" || cfg.TemplateID == "" {
		return nil, errors.New("msg91 auth_key and template_id are required")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	return &Provider{
		cfg:    cfg,
		client: &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func (p *Provider) ID() string          { return "msg91" }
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
	payload := map[string]string{
		"template_id": p.cfg.TemplateID,
		"mobile":      strings.TrimPrefix(otp.To, "+"),
		"authkey":     p.cfg.AuthKey,
		"otp":         otp.OTP,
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
	req.Header.Set("Authkey", p.cfg.AuthKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("msg91 request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("msg91 returned status %d", resp.StatusCode)
	}
	return nil
}
