package failover

import (
	"fmt"
	"sync"
	"time"

	"github.com/knadh/otpgateway/v3/pkg/models"
)

// Provider wraps a primary and fallback models.Provider with a 60s circuit breaker.
type Provider struct {
	primary     models.Provider
	fallback    models.Provider
	cooldown    time.Duration
	maxFailures int

	mu          sync.Mutex
	failures    int
	openUntil   time.Time
	now         func() time.Time
}

// New wraps primary and fallback with a circuit breaker (opens for cooldown after maxFailures).
func New(primary, fallback models.Provider, cooldown time.Duration, maxFailures int) *Provider {
	if cooldown <= 0 {
		cooldown = 60 * time.Second
	}
	if maxFailures <= 0 {
		maxFailures = 3
	}
	return &Provider{
		primary:     primary,
		fallback:    fallback,
		cooldown:    cooldown,
		maxFailures: maxFailures,
		now:         time.Now,
	}
}

func (p *Provider) ID() string          { return p.primary.ID() }
func (p *Provider) ChannelName() string { return p.primary.ChannelName() }
func (p *Provider) ChannelDesc() string { return p.primary.ChannelDesc() }
func (p *Provider) AddressName() string { return p.primary.AddressName() }
func (p *Provider) AddressDesc() string { return p.primary.AddressDesc() }
func (p *Provider) MaxAddressLen() int  { return p.primary.MaxAddressLen() }
func (p *Provider) MaxOTPLen() int      { return p.primary.MaxOTPLen() }
func (p *Provider) MaxBodyLen() int     { return p.primary.MaxBodyLen() }
func (p *Provider) ValidateAddress(to string) error {
	return p.primary.ValidateAddress(to)
}

// Push attempts delivery via primary, opening the circuit and routing to fallback on failures.
func (p *Provider) Push(otp models.OTP, subject string, body []byte) error {
	p.mu.Lock()
	circuitOpen := p.now().Before(p.openUntil)
	p.mu.Unlock()

	if circuitOpen && p.fallback != nil {
		return p.fallback.Push(otp, subject, body)
	}

	err := p.primary.Push(otp, subject, body)
	if err == nil {
		p.mu.Lock()
		p.failures = 0
		p.mu.Unlock()
		return nil
	}

	p.mu.Lock()
	p.failures++
	if p.failures >= p.maxFailures {
		p.openUntil = p.now().Add(p.cooldown)
	}
	p.mu.Unlock()

	if p.fallback != nil {
		if fbErr := p.fallback.Push(otp, subject, body); fbErr == nil {
			return nil
		} else {
			return fmt.Errorf("primary (%s) failed: %w; fallback (%s) failed: %v",
				p.primary.ID(), err, p.fallback.ID(), fbErr)
		}
	}
	return err
}
