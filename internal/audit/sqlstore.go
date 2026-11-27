package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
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
		`CREATE TABLE IF NOT EXISTS otp_apps (
			namespace TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			secret_hash TEXT NOT NULL,
			allowed_channels TEXT NOT NULL,
			is_active BOOLEAN NOT NULL DEFAULT TRUE,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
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

// Ping verifies database connectivity for readiness probes.
func (s *SQLStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// QueryLogs returns paginated, filtered audit history from SQLite or PostgreSQL.
func (s *SQLStore) QueryLogs(ctx context.Context, f LogFilter) (LogPage, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 25
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	var conds []string
	var args []any
	if f.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, f.Status)
	}
	if f.Channel != "" {
		conds = append(conds, "channel = ?")
		args = append(args, f.Channel)
	}
	if f.Namespace != "" {
		conds = append(conds, "namespace = ?")
		args = append(args, f.Namespace)
	}
	if f.Search != "" {
		conds = append(conds, "(LOWER(otp_id) LIKE LOWER(?) OR LOWER(namespace) LIKE LOWER(?))")
		pat := "%" + f.Search + "%"
		args = append(args, pat, pat)
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, s.rebind("SELECT COUNT(*) FROM otp_logs"+where), args...).Scan(&total); err != nil {
		return LogPage{}, err
	}

	queryArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, s.rebind(`SELECT otp_id, namespace, identifier_hash, channel, purpose, status, attempts, provider, provider_msg_id, error_message, sent_at, verified_at, expires_at FROM otp_logs`+where+` ORDER BY sent_at DESC LIMIT ? OFFSET ?`), queryArgs...)
	if err != nil {
		return LogPage{}, err
	}
	defer rows.Close()

	events := make([]Event, 0, f.Limit)
	for rows.Next() {
		var ev Event
		var prov, msgID, errMsg sql.NullString
		var verAt sql.NullTime
		if err := rows.Scan(
			&ev.OTPID, &ev.Namespace, &ev.IdentifierHash, &ev.Channel, &ev.Purpose,
			&ev.Status, &ev.Attempts, &prov, &msgID, &errMsg,
			&ev.SentAt, &verAt, &ev.ExpiresAt,
		); err != nil {
			return LogPage{}, err
		}
		ev.Provider = prov.String
		ev.ProviderMsgID = msgID.String
		ev.ErrorMessage = errMsg.String
		if verAt.Valid {
			t := verAt.Time
			ev.VerifiedAt = &t
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return LogPage{}, err
	}

	src := "sqlite"
	if s.postgres {
		src = "postgres"
	}
	return LogPage{Events: events, Total: total, Source: src}, nil
}

// PersistedApp represents a client application stored in SQLite/PostgreSQL.
type PersistedApp struct {
	Namespace       string
	Name            string
	SecretHash      string
	AllowedChannels []string
	IsActive        bool
}

// LoadApps loads all persisted client applications from otp_apps.
func (s *SQLStore) LoadApps(ctx context.Context) ([]PersistedApp, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT namespace, name, secret_hash, allowed_channels, is_active FROM otp_apps ORDER BY namespace`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PersistedApp
	for rows.Next() {
		var a PersistedApp
		var chJSON string
		if err := rows.Scan(&a.Namespace, &a.Name, &a.SecretHash, &chJSON, &a.IsActive); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(chJSON), &a.AllowedChannels)
		if len(a.AllowedChannels) == 0 {
			a.AllowedChannels = []string{"sms", "email"}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// UpsertApp inserts or updates a client application in otp_apps.
func (s *SQLStore) UpsertApp(ctx context.Context, a PersistedApp) error {
	chJSON, _ := json.Marshal(a.AllowedChannels)
	q := s.rebind(`INSERT INTO otp_apps (namespace, name, secret_hash, allowed_channels, is_active, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(namespace) DO UPDATE SET
			name = excluded.name,
			secret_hash = excluded.secret_hash,
			allowed_channels = excluded.allowed_channels,
			is_active = excluded.is_active,
			updated_at = excluded.updated_at`)
	_, err := s.db.ExecContext(ctx, q, a.Namespace, a.Name, a.SecretHash, string(chJSON), a.IsActive, time.Now().UTC())
	return err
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
