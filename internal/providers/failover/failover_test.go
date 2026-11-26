package failover

import (
	"errors"
	"testing"
	"time"

	"github.com/knadh/otpgateway/v3/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubProvider struct {
	id    string
	err   error
	calls int
}

func (s *stubProvider) ID() string                     { return s.id }
func (s *stubProvider) ChannelName() string            { return "SMS" }
func (s *stubProvider) ChannelDesc() string            { return "desc" }
func (s *stubProvider) AddressName() string            { return "Phone" }
func (s *stubProvider) AddressDesc() string            { return "desc" }
func (s *stubProvider) ValidateAddress(_ string) error { return nil }
func (s *stubProvider) MaxAddressLen() int             { return 16 }
func (s *stubProvider) MaxOTPLen() int                 { return 6 }
func (s *stubProvider) MaxBodyLen() int                { return 160 }
func (s *stubProvider) Push(_ models.OTP, _ string, _ []byte) error {
	s.calls++
	return s.err
}

func TestCircuitBreakerFailover(t *testing.T) {
	primary := &stubProvider{id: "fast2sms", err: errors.New("503")}
	fallback := &stubProvider{id: "msg91"}

	now := time.Unix(1000, 0)
	p := New(primary, fallback, 60*time.Second, 2)
	p.now = func() time.Time { return now }

	// 1st and 2nd failure trigger fallback and open the circuit.
	require.NoError(t, p.Push(models.OTP{OTP: "123456"}, "", nil))
	require.NoError(t, p.Push(models.OTP{OTP: "123456"}, "", nil))
	assert.Equal(t, 2, primary.calls)
	assert.Equal(t, 2, fallback.calls)

	// 3rd call skips primary completely while circuit is open.
	require.NoError(t, p.Push(models.OTP{OTP: "123456"}, "", nil))
	assert.Equal(t, 2, primary.calls)
	assert.Equal(t, 3, fallback.calls)

	// After cooldown, primary is probed again and recovers.
	now = now.Add(61 * time.Second)
	primary.err = nil
	require.NoError(t, p.Push(models.OTP{OTP: "123456"}, "", nil))
	assert.Equal(t, 3, primary.calls)
	assert.Equal(t, 3, fallback.calls)
}
