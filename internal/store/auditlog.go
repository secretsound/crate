package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// AuditEntry is one audit_log row with the actor's name.
type AuditEntry struct {
	ID         string          `json:"id"`
	UserID     *string         `json:"userId"`
	UserName   string          `json:"userName"`
	Action     string          `json:"action"`
	EntityType string          `json:"entityType"`
	EntityID   string          `json:"entityId"`
	DocumentID *string         `json:"documentId"`
	Data       json.RawMessage `json:"data"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"userAgent"`
	CreatedAt  time.Time       `json:"createdAt"`
}

// AuditFilter narrows ListAudit. Empty fields match everything.
type AuditFilter struct {
	DocumentID string
	UserID     string
	// Action matches exactly, or as a prefix when it ends with ".".
	Action string
	From   time.Time
	To     time.Time
	Limit  int
	Offset int
}

func (f AuditFilter) where(s *Store) (string, []any) {
	var conds []string
	var args []any
	if f.DocumentID != "" {
		conds, args = append(conds, `a.doc_id = ?`), append(args, f.DocumentID)
	}
	if f.UserID != "" {
		conds, args = append(conds, `a.user_id = ?`), append(args, f.UserID)
	}
	if f.Action != "" {
		if p, ok := strings.CutSuffix(f.Action, "."); ok {
			conds, args = append(conds, `a.action LIKE ?`), append(args, strings.NewReplacer(`%`, ``, `_`, ``).Replace(p)+".%")
		} else {
			conds, args = append(conds, `a.action = ?`), append(args, f.Action)
		}
	}
	if !f.From.IsZero() {
		conds, args = append(conds, `a.created_at >= ?`), append(args, s.ts(f.From))
	}
	if !f.To.IsZero() {
		conds, args = append(conds, `a.created_at < ?`), append(args, s.ts(f.To))
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListAudit returns audit entries newest first plus the total that match.
// All filters hit the doc/user/action/created_at indexes.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, int, error) {
	if f.Limit < 1 || f.Limit > 5000 {
		f.Limit = 100
	}
	where, args := f.where(s)
	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM audit_log a`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.r.query(ctx, `SELECT a.id, a.user_id, COALESCE(u.display_name, ''), a.action, a.entity_type, a.entity_id, a.doc_id, a.data, a.ip, a.user_agent, a.created_at
		FROM audit_log a LEFT JOIN users u ON u.id = a.user_id`+where+` ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var (
			e    AuditEntry
			data string
			ct   nullTime
		)
		if err := rows.Scan(&e.ID, &e.UserID, &e.UserName, &e.Action, &e.EntityType, &e.EntityID, &e.DocumentID, &data, &e.IP, &e.UserAgent, &ct); err != nil {
			return nil, 0, err
		}
		e.Data, e.CreatedAt = json.RawMessage(data), ct.Time
		if len(e.Data) == 0 {
			e.Data = json.RawMessage("{}")
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// PruneAudit deletes entries older than days (0 keeps everything).
func (s *Store) PruneAudit(ctx context.Context, days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	res, err := s.r.exec(ctx, `DELETE FROM audit_log WHERE created_at < ?`, s.ts(now().AddDate(0, 0, -days)))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// AuditActions lists the distinct actions in the log, for the filter menu.
func (s *Store) AuditActions(ctx context.Context) ([]string, error) {
	rows, err := s.r.query(ctx, `SELECT DISTINCT action FROM audit_log ORDER BY action`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
