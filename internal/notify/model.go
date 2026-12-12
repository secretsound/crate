package notify

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Destination is a configured, reusable notification target.
type Destination struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Provider string         `json:"provider"`
	Config   map[string]any `json:"config"`
	// SecretFields lists which secrets are set; values are never returned.
	SecretFields []string   `json:"secretFields"`
	Enabled      bool       `json:"enabled"`
	CreatedBy    *string    `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	LastError    string     `json:"lastError"`

	Secrets map[string]string `json:"-"`
}

// ConfigString returns a config value as a string.
func (d *Destination) ConfigString(key string) string {
	switch v := d.Config[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// ConfigBool returns a boolean config value.
func (d *Destination) ConfigBool(key string) bool {
	b, _ := d.Config[key].(bool)
	return b
}

// ConfigStringList accepts a JSON array or a comma/newline separated string.
func (d *Destination) ConfigStringList(key string) []string {
	var out []string
	switch v := d.Config[key].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case []string:
		for _, s := range v {
			if strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case string:
		for _, s := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// ConfigStringMap returns an object of string values (e.g. headers).
func (d *Destination) ConfigStringMap(key string) map[string]string {
	out := map[string]string{}
	switch v := d.Config[key].(type) {
	case map[string]any:
		for k, x := range v {
			if s, ok := x.(string); ok {
				out[k] = s
			}
		}
	case map[string]string:
		for k, s := range v {
			out[k] = s
		}
	}
	return out
}

// Notification is an in-app notification for one user.
type Notification struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	Link       string     `json:"link"`
	Level      string     `json:"level"`
	RuleID     *string    `json:"ruleId"`
	DocumentID *string    `json:"documentId"`
	ReadAt     *time.Time `json:"readAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// Ref links a notification to what caused it.
type Ref struct {
	RuleID     string
	DocumentID string
	Level      string // info, success, warning, error
}

// Preferences are per-user delivery settings. In-app notifications are
// always stored; push and email follow these switches and quiet hours.
type Preferences struct {
	Push       bool       `json:"push"`
	Email      bool       `json:"email"`
	QuietHours QuietHours `json:"quietHours"`
}

// QuietHours defers push and email during a daily window.
type QuietHours struct {
	Enabled  bool   `json:"enabled"`
	Start    string `json:"start"` // "22:00"
	End      string `json:"end"`   // "07:00"
	Timezone string `json:"timezone"`
}

// DefaultPreferences are used until a user saves their own.
func DefaultPreferences() Preferences {
	return Preferences{Push: true, QuietHours: QuietHours{Start: "22:00", End: "07:00"}}
}

func parseClock(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// Validate checks the quiet hours fields.
func (q QuietHours) Validate() error {
	if _, ok := parseClock(q.Start); !ok {
		return fmt.Errorf("quietHours.start must be HH:MM")
	}
	if _, ok := parseClock(q.End); !ok {
		return fmt.Errorf("quietHours.end must be HH:MM")
	}
	if q.Timezone != "" {
		if _, err := time.LoadLocation(q.Timezone); err != nil {
			return fmt.Errorf("unknown timezone %q", q.Timezone)
		}
	}
	return nil
}

// Until reports whether now falls in the quiet window and, if so, when it
// ends. Windows may wrap past midnight (22:00-07:00).
func (q QuietHours) Until(now time.Time) (time.Time, bool) {
	if !q.Enabled {
		return time.Time{}, false
	}
	start, ok1 := parseClock(q.Start)
	end, ok2 := parseClock(q.End)
	if !ok1 || !ok2 || start == end {
		return time.Time{}, false
	}
	loc := time.Local
	if q.Timezone != "" {
		if l, err := time.LoadLocation(q.Timezone); err == nil {
			loc = l
		}
	}
	local := now.In(loc)
	mins := local.Hour()*60 + local.Minute()
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	at := func(day time.Time, m int) time.Time { return day.Add(time.Duration(m) * time.Minute) }
	if start < end {
		if mins >= start && mins < end {
			return at(midnight, end), true
		}
		return time.Time{}, false
	}
	switch {
	case mins >= start:
		return at(midnight.AddDate(0, 0, 1), end), true
	case mins < end:
		return at(midnight, end), true
	}
	return time.Time{}, false
}

func decodePrefs(raw string) Preferences {
	p := DefaultPreferences()
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &p)
	}
	return p
}
