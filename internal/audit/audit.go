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

// LogFilter specifies pagination and filtering options for querying audit history.
type LogFilter struct {
	Namespace string
	Status    string
	Channel   string
	Search    string
	Limit     int
	Offset    int
}

// LogPage represents a paginated slice of audit events from DB or memory.
type LogPage struct {
	Events []Event
	Total  int
	Source string // "sqlite", "postgres", or "memory"
}

// LogQuerier is optionally implemented by persistent audit stores.
type LogQuerier interface {
	QueryLogs(ctx context.Context, f LogFilter) (LogPage, error)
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

// Query returns paginated audit logs from the persistent DB store if supported,
// or falls back to the in-memory ring buffer.
func (a *AsyncLogger) Query(ctx context.Context, f LogFilter) LogPage {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 25
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	if q, ok := a.store.(LogQuerier); ok {
		if page, err := q.QueryLogs(ctx, f); err == nil {
			return page
		} else if a.log != nil {
			a.log.Warn("audit DB query failed, falling back to ring buffer", "error", err)
		}
	}

	all := a.Recent(200)
	filtered := make([]Event, 0, len(all))
	for _, ev := range all {
		if f.Status != "" && ev.Status != f.Status {
			continue
		}
		if f.Channel != "" && ev.Channel != f.Channel {
			continue
		}
		if f.Namespace != "" && ev.Namespace != f.Namespace {
			continue
		}
		if f.Search != "" && !containsFold(ev.OTPID, f.Search) && !containsFold(ev.Namespace, f.Search) {
			continue
		}
		filtered = append(filtered, ev)
	}
	total := len(filtered)
	if f.Offset >= total {
		return LogPage{Events: []Event{}, Total: total, Source: "memory"}
	}
	end := f.Offset + f.Limit
	if end > total {
		end = total
	}
	return LogPage{Events: filtered[f.Offset:end], Total: total, Source: "memory"}
}

func containsFold(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	if len(s) < len(sub) {
		return false
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			c1, c2 := s[i+j], sub[j]
			if c1 >= 'A' && c1 <= 'Z' {
				c1 += 'a' - 'A'
			}
			if c2 >= 'A' && c2 <= 'Z' {
				c2 += 'a' - 'A'
			}
			if c1 != c2 {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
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
