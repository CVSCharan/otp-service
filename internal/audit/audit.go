package audit

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Status values recorded in otp_logs.
const (
	StatusSent        = "sent"
	StatusResent      = "resent"
	StatusVerified    = "verified"
	StatusExpired     = "expired"
	StatusFailed      = "failed"
	StatusMaxAttempts = "max_attempts"
)

// Event represents an immutable OTP lifecycle audit record (never contains raw PII or OTP codes).
type Event struct {
	OTPID          string
	Namespace      string
	IdentifierHash string // HMAC-SHA256(normalized_identifier, AUDIT_PEPPER)
	Channel        string
	Purpose        string
	Status         string
	Attempts       int
	Provider       string
	ProviderMsgID  string
	ErrorMessage   string
	SentAt         time.Time
	VerifiedAt     *time.Time
	ExpiresAt      time.Time
}

// Store is the persistence interface implemented by none, sqlite, and postgres drivers.
type Store interface {
	Write(ctx context.Context, ev Event) error
	PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	Close() error
}

// NoopStore is used when AUDIT_DRIVER=none (ultra-lean Redis-only mode).
type NoopStore struct{}

func (NoopStore) Write(_ context.Context, _ Event) error                 { return nil }
func (NoopStore) PruneOlderThan(_ context.Context, _ time.Time) (int64, error) { return 0, nil }
func (NoopStore) Close() error                                           { return nil }

// AsyncLogger buffers audit events on a bounded channel so DB latency never slows down /send or /verify.
// It also retains a thread-safe ring buffer of the most recent 200 events for the Admin UI.
type AsyncLogger struct {
	store Store
	log   *slog.Logger
	ch    chan Event
	wg    sync.WaitGroup

	ringMu sync.RWMutex
	ring   []Event
}

// NewAsyncLogger starts a background worker writing to store.
func NewAsyncLogger(store Store, log *slog.Logger, bufferSize int) *AsyncLogger {
	if store == nil {
		store = NoopStore{}
	}
	if bufferSize <= 0 {
		bufferSize = 1024
	}
	a := &AsyncLogger{
		store: store,
		log:   log,
		ch:    make(chan Event, bufferSize),
		ring:  make([]Event, 0, 200),
	}
	a.wg.Add(1)
	go a.run()
	return a
}

// Log enqueues an audit event without blocking the caller. Drops with a warning if the buffer is full.
func (a *AsyncLogger) Log(ev Event) {
	a.ringMu.Lock()
	if len(a.ring) >= 200 {
		copy(a.ring, a.ring[1:])
		a.ring[len(a.ring)-1] = ev
	} else {
		a.ring = append(a.ring, ev)
	}
	a.ringMu.Unlock()

	select {
	case a.ch <- ev:
	default:
		if a.log != nil {
			a.log.Warn("audit buffer full; dropping event", "otp_id", ev.OTPID, "status", ev.Status)
		}
	}
}

// Recent returns up to limit most recent audit events (newest first).
func (a *AsyncLogger) Recent(limit int) []Event {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	a.ringMu.RLock()
	defer a.ringMu.RUnlock()

	n := len(a.ring)
	if n == 0 {
		return nil
	}
	if limit > n {
		limit = n
	}
	out := make([]Event, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		out = append(out, a.ring[i])
	}
	return out
}

func (a *AsyncLogger) run() {
	defer a.wg.Done()
	for ev := range a.ch {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := a.store.Write(ctx, ev); err != nil && a.log != nil {
			a.log.Warn("failed to write audit event", "otp_id", ev.OTPID, "error", err)
		}
		cancel()
	}
}

// Flush drains all buffered events and closes the underlying store on graceful shutdown.
func (a *AsyncLogger) Flush() error {
	close(a.ch)
	a.wg.Wait()
	return a.store.Close()
}
