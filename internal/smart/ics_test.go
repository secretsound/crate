package smart

import (
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// icsNode is a tiny RFC 5545 parse tree used to sanity check output.
type icsNode struct {
	Name     string
	Props    []icsProp
	Children []*icsNode
}

type icsProp struct{ Name, Params, Value string }

func (n *icsNode) get(name string) string {
	for _, p := range n.Props {
		if p.Name == name {
			return p.Value
		}
	}
	return ""
}

func (n *icsNode) all(name string) []*icsNode {
	var out []*icsNode
	for _, c := range n.Children {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

func parseICS(t *testing.T, raw string) *icsNode {
	t.Helper()
	if !strings.HasSuffix(raw, "\r\n") || strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), "\n") {
		t.Fatal("lines must end in CRLF")
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSuffix(raw, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("line longer than 75 octets: %q", l)
		}
		if strings.HasPrefix(l, " ") && len(lines) > 0 {
			lines[len(lines)-1] += l[1:]
			continue
		}
		lines = append(lines, l)
	}
	root := &icsNode{}
	stack := []*icsNode{root}
	for _, l := range lines {
		name, rest, ok := strings.Cut(l, ":")
		if !ok {
			t.Fatalf("bad content line %q", l)
		}
		top := stack[len(stack)-1]
		switch name {
		case "BEGIN":
			n := &icsNode{Name: rest}
			top.Children = append(top.Children, n)
			stack = append(stack, n)
		case "END":
			if top.Name != rest {
				t.Fatalf("END:%s closes %s", rest, top.Name)
			}
			stack = stack[:len(stack)-1]
		default:
			pn, params, _ := strings.Cut(name, ";")
			top.Props = append(top.Props, icsProp{pn, params, rest})
		}
	}
	if len(stack) != 1 || len(root.Children) != 1 || root.Children[0].Name != "VCALENDAR" {
		t.Fatal("unbalanced calendar")
	}
	return root.Children[0]
}

func TestBuildICS(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	events := EventsFromDates([]store.CalendarDate{
		{DocumentID: "d1", Title: "Car insurance, 2026; policy", FieldKey: "renewal_date", FieldName: "Renewal date", Date: "2027-01-31", Kind: "Insurance", Correspondent: "Acme"},
		{DocumentID: "d2", Title: "Électricité facture avec un titre extrêmement long qui doit être replié sur plusieurs lignes pour respecter la limite", FieldKey: "due_date", FieldName: "Due date", Date: "2026-12-31"},
		{DocumentID: "d3", Title: "Broken", FieldKey: "x", FieldName: "X", Date: "not-a-date"},
	}, func(id string) string { return "https://crate.example/documents/" + id })
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2 (invalid dates dropped)", len(events))
	}
	cal := parseICS(t, BuildICS("Crate: Family", events, stamp))
	if cal.get("VERSION") != "2.0" || cal.get("PRODID") == "" || cal.get("X-WR-CALNAME") != "Crate: Family" {
		t.Fatalf("header = %+v", cal.Props)
	}
	vevents := cal.all("VEVENT")
	if len(vevents) != 2 {
		t.Fatalf("VEVENT count = %d", len(vevents))
	}
	ev := vevents[0]
	if ev.get("UID") != "d1-renewal_date@crate" || ev.get("DTSTAMP") != "20261201T100000Z" {
		t.Fatalf("uid/stamp = %q %q", ev.get("UID"), ev.get("DTSTAMP"))
	}
	for _, p := range ev.Props {
		if p.Name == "DTSTART" && (p.Params != "VALUE=DATE" || p.Value != "20270131") {
			t.Fatalf("DTSTART = %+v", p)
		}
		if p.Name == "DTEND" && p.Value != "20270201" {
			t.Fatalf("DTEND = %+v", p)
		}
	}
	if got := ev.get("SUMMARY"); got != `Renewal date: Car insurance\, 2026\; policy` {
		t.Fatalf("summary = %q", got)
	}
	if ev.get("URL") != "https://crate.example/documents/d1" || ev.get("CATEGORIES") != "expiry" {
		t.Fatalf("url/category = %q %q", ev.get("URL"), ev.get("CATEGORIES"))
	}
	if !strings.Contains(ev.get("DESCRIPTION"), `From: Acme\nKind: Insurance`) {
		t.Fatalf("description = %q", ev.get("DESCRIPTION"))
	}
	alarms := ev.all("VALARM")
	if len(alarms) != 2 || alarms[0].get("TRIGGER") != "-P7D" || alarms[1].get("TRIGGER") != "-P1D" || alarms[0].get("ACTION") != "DISPLAY" {
		t.Fatalf("alarms = %+v", alarms)
	}
	if vevents[1].get("CATEGORIES") != "due" {
		t.Fatalf("due category = %q", vevents[1].get("CATEGORIES"))
	}
	// Folded long summaries unfold to the original text.
	if !strings.HasPrefix(vevents[1].get("SUMMARY"), "Due date: Électricité facture") {
		t.Fatalf("unfolded summary = %q", vevents[1].get("SUMMARY"))
	}
}

func TestBuildICSEmpty(t *testing.T) {
	cal := parseICS(t, BuildICS("Crate", nil, time.Now()))
	if len(cal.all("VEVENT")) != 0 {
		t.Fatal("expected no events")
	}
}

func TestDateKind(t *testing.T) {
	cases := map[[2]string]string{
		{"expiry_date", "Expiry date"}:   "expiry",
		{"renewal", "Renewal"}:           "expiry",
		{"due_date", "Due date"}:         "due",
		{"pay_by", "Pay by"}:             "due",
		{"birthday", "Birthday"}:         "date",
		{"policy_end", "Policy end"}:     "expiry",
		{"friend_date", "Friend's date"}: "date",
		{"valid_until", "Valid until"}:   "expiry",
		{"service_deadline", "Deadline"}: "due",
	}
	for in, want := range cases {
		if got := DateKind(in[0], in[1]); got != want {
			t.Errorf("DateKind(%v) = %s, want %s", in, got, want)
		}
	}
}
