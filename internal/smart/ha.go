package smart

import (
	"sort"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Defaults for the Home Assistant summary windows.
const (
	DefaultExpiringDays = 30
	DefaultBillsDays    = 14
	maxNextItems        = 5
)

// HADate is one upcoming date in the Home Assistant summary.
type HADate struct {
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	Field      string `json:"field"`
	Date       string `json:"date"`
	// Days is how many days from today the date falls (0 = today).
	Days int `json:"days"`
}

// HADates is a counted, dated list.
type HADates struct {
	// Count is the number of distinct documents with a date in the window.
	Count int      `json:"count"`
	Next  []HADate `json:"next"`
}

// HASummary splits upcoming date field values into expiries and bills.
type HASummary struct {
	Expiring HADates
	Bills    HADates
}

// SummarizeHADates sorts date field values into "expiring soon" (expiry or
// renewal fields within expiringDays) and "bills due" (due, deadline or pay-by
// fields within billsDays). Past dates are ignored. Dates must be sorted or
// not: the result is ordered by date either way.
func SummarizeHADates(dates []store.CalendarDate, today time.Time, expiringDays, billsDays int) HASummary {
	if expiringDays < 1 {
		expiringDays = DefaultExpiringDays
	}
	if billsDays < 1 {
		billsDays = DefaultBillsDays
	}
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	var expiring, bills []HADate
	for _, d := range dates {
		t, err := time.Parse("2006-01-02", d.Date)
		if err != nil {
			continue
		}
		days := int(t.Sub(start).Hours() / 24)
		if days < 0 {
			continue
		}
		item := HADate{DocumentID: d.DocumentID, Title: d.Title, Field: d.FieldName, Date: d.Date, Days: days}
		switch DateKind(d.FieldKey, d.FieldName) {
		case "expiry":
			if days <= expiringDays {
				expiring = append(expiring, item)
			}
		case "due":
			if days <= billsDays {
				bills = append(bills, item)
			}
		}
	}
	return HASummary{Expiring: haList(expiring), Bills: haList(bills)}
}

func haList(items []HADate) HADates {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Date != items[j].Date {
			return items[i].Date < items[j].Date
		}
		return items[i].DocumentID < items[j].DocumentID
	})
	docs := map[string]bool{}
	for _, it := range items {
		docs[it.DocumentID] = true
	}
	out := HADates{Count: len(docs), Next: []HADate{}}
	for _, it := range items {
		if len(out.Next) == maxNextItems {
			break
		}
		out.Next = append(out.Next, it)
	}
	return out
}
