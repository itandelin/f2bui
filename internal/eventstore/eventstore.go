package eventstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type Kind string

const (
	KindAudit                Kind = "audit"
	KindBan                  Kind = "ban"
	KindUnban                Kind = "unban"
	KindServiceState         Kind = "service_state"
	KindNotificationDelivery Kind = "notification_delivery"
	KindOperational          Kind = "operational"
	KindLog                  Kind = "log"
)

type Event struct {
	ID       string            `json:"id"`
	Kind     Kind              `json:"kind"`
	Time     time.Time         `json:"time"`
	Actor    string            `json:"actor,omitempty"`
	Action   string            `json:"action,omitempty"`
	Result   string            `json:"result,omitempty"`
	Jail     string            `json:"jail,omitempty"`
	IP       string            `json:"ip,omitempty"`
	Severity string            `json:"severity,omitempty"`
	Message  string            `json:"message,omitempty"`
	Context  map[string]string `json:"context,omitempty"`
}

type AuditEntry struct {
	ID      string            `json:"id"`
	Time    time.Time         `json:"time"`
	Actor   string            `json:"actor"`
	Action  string            `json:"action"`
	Result  string            `json:"result"`
	Context map[string]string `json:"context,omitempty"`
}

type EventFilter struct {
	Kind     Kind
	Jail     string
	IP       string
	Severity string
	Since    time.Time
	Until    time.Time
	Limit    int
}

type Store struct {
	path string
	db   *sql.DB
}

func Open(path string) (*Store, error) {
	if err := ensureParent(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open event store: %w", err)
	}
	store := &Store{path: path, db: db}
	if err := store.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) RecordEvent(ctx context.Context, event Event) error {
	if event.ID == "" {
		event.ID = uuid.NewString()
	}
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	} else {
		event.Time = event.Time.UTC()
	}
	contextJSON, err := json.Marshal(event.Context)
	if err != nil {
		return fmt.Errorf("event store write failed: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `insert into events (id, kind, time, actor, action, result, jail, ip, severity, message, context_json) values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.ID, string(event.Kind), event.Time.Format(time.RFC3339Nano), event.Actor, event.Action, event.Result, event.Jail, event.IP, event.Severity, event.Message, string(contextJSON))
	if err != nil {
		return fmt.Errorf("event store write failed: %w", err)
	}
	return nil
}

func (s *Store) QueryEvents(ctx context.Context, filter EventFilter) ([]Event, error) {
	where, args := filter.where()
	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	query := `select id, kind, time, actor, action, result, jail, ip, severity, message, context_json from events` + where + ` order by time desc limit ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("event store query failed: %w", err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("event store query failed: %w", err)
	}
	return events, nil
}

func (s *Store) RecordAudit(ctx context.Context, entry AuditEntry) error {
	return s.RecordEvent(ctx, Event{ID: entry.ID, Kind: KindAudit, Time: entry.Time, Actor: entry.Actor, Action: entry.Action, Result: entry.Result, Context: entry.Context})
}

func (s *Store) RecentAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	events, err := s.QueryEvents(ctx, EventFilter{Kind: KindAudit, Limit: limit})
	if err != nil {
		return nil, err
	}
	audit := make([]AuditEntry, 0, len(events))
	for _, event := range events {
		audit = append(audit, AuditEntry{ID: event.ID, Time: event.Time, Actor: event.Actor, Action: event.Action, Result: event.Result, Context: event.Context})
	}
	return audit, nil
}

func (s *Store) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `create table if not exists events (
id text primary key,
kind text not null,
time text not null,
actor text not null default '',
action text not null default '',
result text not null default '',
jail text not null default '',
ip text not null default '',
severity text not null default '',
message text not null default '',
context_json text not null default '{}'
);
create index if not exists idx_events_kind_time on events(kind, time);
create index if not exists idx_events_jail_ip_time on events(jail, ip, time);
create index if not exists idx_events_severity_time on events(severity, time);`)
	if err != nil {
		return fmt.Errorf("initialize event store: %w", err)
	}
	return nil
}

func (f EventFilter) where() (string, []any) {
	var clauses []string
	var args []any
	if f.Kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, string(f.Kind))
	}
	if f.Jail != "" {
		clauses = append(clauses, "jail = ?")
		args = append(args, f.Jail)
	}
	if f.IP != "" {
		clauses = append(clauses, "ip = ?")
		args = append(args, f.IP)
	}
	if f.Severity != "" {
		clauses = append(clauses, "severity = ?")
		args = append(args, f.Severity)
	}
	if !f.Since.IsZero() {
		clauses = append(clauses, "time >= ?")
		args = append(args, f.Since.UTC().Format(time.RFC3339Nano))
	}
	if !f.Until.IsZero() {
		clauses = append(clauses, "time <= ?")
		args = append(args, f.Until.UTC().Format(time.RFC3339Nano))
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " where " + strings.Join(clauses, " and "), args
}

type eventScanner interface {
	Scan(dest ...any) error
}

func scanEvent(scanner eventScanner) (Event, error) {
	var event Event
	var kind, timestamp, contextJSON string
	if err := scanner.Scan(&event.ID, &kind, &timestamp, &event.Actor, &event.Action, &event.Result, &event.Jail, &event.IP, &event.Severity, &event.Message, &contextJSON); err != nil {
		return Event{}, fmt.Errorf("event store scan failed: %w", err)
	}
	event.Kind = Kind(kind)
	parsed, err := time.Parse(time.RFC3339Nano, timestamp)
	if err == nil {
		event.Time = parsed
	}
	if contextJSON != "" && contextJSON != "null" {
		_ = json.Unmarshal([]byte(contextJSON), &event.Context)
	}
	return event, nil
}

func ensureParent(path string) error {
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}
