package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// SQLStore implements Store over database/sql for both SQLite (WAL) and PostgreSQL.
type SQLStore struct {
	db       *sql.DB
	postgres bool
}

// NewSQLStore wraps an open *sql.DB, applies schema DDL, and enables WAL mode for SQLite.
func NewSQLStore(ctx context.Context, db *sql.DB, isPostgres bool) (*SQLStore, error) {
	s := &SQLStore{db: db, postgres: isPostgres}
	if !isPostgres {
		if _, err := db.ExecContext(ctx, `PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
			return nil, fmt.Errorf("failed to configure sqlite WAL: %w", err)
		}
	}
	if err := s.ensureSchema(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLStore) ensureSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS otp_logs (
			id TEXT PRIMARY KEY,
			otp_id TEXT NOT NULL,
			namespace TEXT NOT NULL,
			identifier_hash TEXT NOT NULL,
			channel TEXT NOT NULL,
			purpose TEXT NOT NULL,
			status TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			provider TEXT,
			provider_msg_id TEXT,
			error_message TEXT,
			sent_at TIMESTAMP NOT NULL,
			verified_at TIMESTAMP,
			expires_at TIMESTAMP NOT NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_otp_logs_sent_at ON otp_logs(sent_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_otp_logs_namespace ON otp_logs(namespace)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("audit schema init failed: %w", err)
		}
	}
	return nil
}

func (s *SQLStore) rebind(query string) string {
	if !s.postgres {
		return query
	}
	var b strings.Builder
	idx := 1
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			fmt.Fprintf(&b, "$%d", idx)
			idx++
		} else {
			b.WriteByte(query[i])
		}
	}
	return b.String()
}

func (s *SQLStore) Write(ctx context.Context, ev Event) error {
	idBytes := make([]byte, 12)
	_, _ = rand.Read(idBytes)
	rowID := "log_" + hex.EncodeToString(idBytes)

	q := s.rebind(`INSERT INTO otp_logs (
		id, otp_id, namespace, identifier_hash, channel, purpose,
		status, attempts, provider, provider_msg_id, error_message,
		sent_at, verified_at, expires_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)

	_, err := s.db.ExecContext(ctx, q,
		rowID, ev.OTPID, ev.Namespace, ev.IdentifierHash, ev.Channel, ev.Purpose,
		ev.Status, ev.Attempts, ev.Provider, ev.ProviderMsgID, ev.ErrorMessage,
		ev.SentAt.UTC(), ev.VerifiedAt, ev.ExpiresAt.UTC(),
	)
	return err
}

func (s *SQLStore) PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	q := s.rebind(`DELETE FROM otp_logs WHERE sent_at < ?`)
	res, err := s.db.ExecContext(ctx, q, cutoff.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *SQLStore) Close() error {
	return s.db.Close()
}

// StartRetentionPruner periodically deletes audit logs older than retentionDays (e.g. 90 days).
func StartRetentionPruner(ctx context.Context, store Store, retentionDays int, log *slog.Logger) {
	if retentionDays <= 0 {
		retentionDays = 90
	}
	ticker := time.NewTicker(24 * time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cutoff := time.Now().AddDate(0, 0, -retentionDays)
				deleted, err := store.PruneOlderThan(ctx, cutoff)
				if err != nil && log != nil {
					log.Warn("audit retention prune failed", "error", err)
				} else if deleted > 0 && log != nil {
					log.Info("pruned expired audit logs", "deleted", deleted, "retention_days", retentionDays)
				}
			}
		}
	}()
}
