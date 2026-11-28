package dsproxy

import (
	"context"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DBLogger persists incoming visitor prompts and IPs to PostgreSQL.
type DBLogger struct {
	pool *pgxpool.Pool
	log  *log.Logger
}

// ChatLogEntry represents one persisted visitor question row.
type ChatLogEntry struct {
	ID         int64     `json:"id"`
	IP         string    `json:"ip"`
	Question   string    `json:"question"`
	FullPrompt string    `json:"full_prompt"`
	Model      string    `json:"model"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
}

// NewDBLogger initializes a Postgres pool and ensures the chat_logs table exists.
// Returns nil when databaseURL is empty so local runs without Postgres still work.
func NewDBLogger(ctx context.Context, databaseURL string, logger *log.Logger) *DBLogger {
	if strings.TrimSpace(databaseURL) == "" {
		return nil
	}
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		logger.Printf("  DB logger : disabled (invalid DATABASE_URL: %v)", err)
		return nil
	}
	cfg.MaxConns = 5

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		logger.Printf("  DB logger : disabled (connect failed: %v)", err)
		return nil
	}

	d := &DBLogger{pool: pool, log: logger}
	if err := d.ensureSchema(ctx); err != nil {
		logger.Printf("  DB logger : warning (schema init deferred: %v)", err)
	} else {
		logger.Printf("  DB logger : ENABLED (Postgres chat_logs ready)")
	}
	return d
}

func (d *DBLogger) ensureSchema(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	const ddl = `
CREATE TABLE IF NOT EXISTS chat_logs (
	id BIGSERIAL PRIMARY KEY,
	ip TEXT NOT NULL,
	question TEXT NOT NULL,
	full_prompt TEXT NOT NULL,
	model TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_chat_logs_created_at ON chat_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_chat_logs_ip ON chat_logs (ip);`
	_, err := d.pool.Exec(c, ddl)
	return err
}

// LogQuestion writes a visitor question and IP asynchronously so streaming latency is unaffected.
func (d *DBLogger) LogQuestion(ip, question, fullPrompt, model, userAgent string) {
	if d == nil || d.pool == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		const q = `INSERT INTO chat_logs (ip, question, full_prompt, model, user_agent) VALUES ($1, $2, $3, $4, $5)`
		if _, err := d.pool.Exec(ctx, q, ip, question, fullPrompt, model, userAgent); err != nil {
			// Attempt schema creation once in case Postgres was still starting at boot.
			if schemaErr := d.ensureSchema(ctx); schemaErr == nil {
				if _, retryErr := d.pool.Exec(ctx, q, ip, question, fullPrompt, model, userAgent); retryErr == nil {
					return
				}
			}
			d.log.Printf("DB insert error: %v", err)
		}
	}()
}

// RecentLogs returns the most recent logged visitor questions.
func (d *DBLogger) RecentLogs(ctx context.Context, limit int) ([]ChatLogEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, ip, question, full_prompt, model, user_agent, created_at
		FROM chat_logs
		ORDER BY created_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]ChatLogEntry, 0)
	for rows.Next() {
		var e ChatLogEntry
		if err := rows.Scan(&e.ID, &e.IP, &e.Question, &e.FullPrompt, &e.Model, &e.UserAgent, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// Close closes the underlying Postgres pool.
func (d *DBLogger) Close() {
	if d != nil && d.pool != nil {
		d.pool.Close()
	}
}

func extractClientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func extractUserQuestion(prompt string) string {
	const marker = "[Mensagem atual do usuário]\n"
	if idx := strings.LastIndex(prompt, marker); idx >= 0 {
		q := strings.TrimSpace(prompt[idx+len(marker):])
		if q != "" {
			return q
		}
	}
	return strings.TrimSpace(prompt)
}
