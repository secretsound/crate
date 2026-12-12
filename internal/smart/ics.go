// Package smart holds Crate's rule-based "smart extras": the calendar feed,
// gap detection, life event checklists, the year in review and PII detection.
// Anything that needs a language model lives in internal/ai instead.
package smart

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/crate-docs/crate/internal/store"
)

// CalEvent is one all-day calendar entry.
type CalEvent struct {
	UID         string
	Date        string // YYYY-MM-DD
	Summary     string
	Description string
	URL         string
	Category    string
	// AlarmDays lists how many days before the event reminders fire.
	AlarmDays []int
}

// DefaultAlarmDays are the reminders every calendar event carries.
var DefaultAlarmDays = []int{7, 1}

var (
	dueRe    = regexp.MustCompile(`\bdue\b|deadline|pay[\s_-]?by`)
	expiryRe = regexp.MustCompile(`expir|renew|valid[\s_-]?until|\bend\b|ends`)
)

// DateKind classifies a date field as expiry, due or plain date, using the
// same rules as the web app's calendar view.
func DateKind(key, name string) string {
	text := strings.ToLower(key + " " + name)
	switch {
	case expiryRe.MatchString(text):
		return "expiry"
	case dueRe.MatchString(text):
		return "due"
	}
	return "date"
}

// EventsFromDates turns date field values into calendar events. link builds
// the URL of a document and may be nil.
func EventsFromDates(dates []store.CalendarDate, link func(docID string) string) []CalEvent {
	out := make([]CalEvent, 0, len(dates))
	for _, d := range dates {
		if _, err := time.Parse("2006-01-02", d.Date); err != nil {
			continue
		}
		ev := CalEvent{
			UID:       d.DocumentID + "-" + d.FieldKey + "@crate",
			Date:      d.Date,
			Summary:   d.FieldName + ": " + d.Title,
			Category:  DateKind(d.FieldKey, d.FieldName),
			AlarmDays: DefaultAlarmDays,
		}
		var parts []string
		if d.Correspondent != "" {
			parts = append(parts, "From: "+d.Correspondent)
		}
		if d.Kind != "" {
			parts = append(parts, "Kind: "+d.Kind)
		}
		if link != nil {
			ev.URL = link(d.DocumentID)
			if ev.URL != "" {
				parts = append(parts, ev.URL)
			}
		}
		ev.Description = strings.Join(parts, "\n")
		out = append(out, ev)
	}
	return out
}

// BuildICS renders an RFC 5545 calendar. stamp is DTSTAMP, passed in so
// output is deterministic in tests.
func BuildICS(name string, events []CalEvent, stamp time.Time) string {
	var b strings.Builder
	line := func(s string) { writeFolded(&b, s) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Crate//Document Archive//EN")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + escapeText(name))
	line("REFRESH-INTERVAL;VALUE=DURATION:PT12H")
	line("X-PUBLISHED-TTL:PT12H")
	ds := stamp.UTC().Format("20060102T150405Z")
	for _, ev := range events {
		day, err := time.Parse("2006-01-02", ev.Date)
		if err != nil {
			continue
		}
		line("BEGIN:VEVENT")
		line("UID:" + escapeText(ev.UID))
		line("DTSTAMP:" + ds)
		line("DTSTART;VALUE=DATE:" + day.Format("20060102"))
		line("DTEND;VALUE=DATE:" + day.AddDate(0, 0, 1).Format("20060102"))
		line("SUMMARY:" + escapeText(ev.Summary))
		if ev.Description != "" {
			line("DESCRIPTION:" + escapeText(ev.Description))
		}
		if ev.URL != "" {
			line("URL:" + ev.URL)
		}
		if ev.Category != "" {
			line("CATEGORIES:" + escapeText(ev.Category))
		}
		line("TRANSP:TRANSPARENT")
		for _, n := range ev.AlarmDays {
			line("BEGIN:VALARM")
			line("ACTION:DISPLAY")
			line("DESCRIPTION:" + escapeText(ev.Summary))
			line("TRIGGER:-P" + strconv.Itoa(n) + "D")
			line("END:VALARM")
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.String()
}

var icsEscaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)

func escapeText(s string) string { return icsEscaper.Replace(s) }

// writeFolded writes a content line terminated by CRLF, folding at 75
// octets without splitting a UTF-8 character.
func writeFolded(b *strings.Builder, s string) {
	const limit = 75
	first := true
	for len(s) > 0 {
		max := limit
		if !first {
			max = limit - 1 // the leading space counts
		}
		if len(s) <= max {
			if !first {
				b.WriteByte(' ')
			}
			b.WriteString(s)
			break
		}
		cut := max
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		if !first {
			b.WriteByte(' ')
		}
		b.WriteString(s[:cut])
		b.WriteString("\r\n")
		s = s[cut:]
		first = false
	}
	b.WriteString("\r\n")
}
