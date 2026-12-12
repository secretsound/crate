package smart

import (
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func TestSummarizeHADates(t *testing.T) {
	today := time.Date(2026, 3, 10, 15, 30, 0, 0, time.UTC)
	d := func(doc, key, name, date string) store.CalendarDate {
		return store.CalendarDate{DocumentID: doc, Title: "T" + doc, FieldKey: key, FieldName: name, Date: date}
	}
	dates := []store.CalendarDate{
		d("1", "expiry_date", "Expiry date", "2026-03-09"),   // yesterday: ignored
		d("2", "expiry_date", "Expiry date", "2026-03-10"),   // today
		d("3", "renewal", "Renewal", "2026-04-09"),           // day 30: in
		d("4", "expiry_date", "Expiry date", "2026-04-10"),   // day 31: out
		d("5", "due_date", "Due date", "2026-03-24"),         // day 14: in
		d("6", "due_date", "Due date", "2026-03-25"),         // day 15: out
		d("7", "due_date", "Due date", "2026-03-11"),         // in
		d("7", "pay_by", "Pay by", "2026-03-12"),             // same doc twice: counted once
		d("8", "invoice_date", "Invoice date", "2026-03-11"), // plain date: neither
		d("9", "x", "Bad", "not-a-date"),
	}
	got := SummarizeHADates(dates, today, 0, 0)
	if got.Expiring.Count != 2 || len(got.Expiring.Next) != 2 || got.Expiring.Next[0].DocumentID != "2" || got.Expiring.Next[0].Days != 0 || got.Expiring.Next[1].Days != 30 {
		t.Fatalf("expiring = %+v", got.Expiring)
	}
	if got.Bills.Count != 2 || len(got.Bills.Next) != 3 || got.Bills.Next[0].Date != "2026-03-11" || got.Bills.Next[2].Date != "2026-03-24" {
		t.Fatalf("bills = %+v", got.Bills)
	}

	wide := SummarizeHADates(dates, today, 60, 3)
	if wide.Expiring.Count != 3 || wide.Bills.Count != 1 {
		t.Fatalf("custom windows: %+v", wide)
	}

	empty := SummarizeHADates(nil, today, 0, 0)
	if empty.Expiring.Count != 0 || empty.Expiring.Next == nil || empty.Bills.Next == nil {
		t.Fatalf("empty must serialize as [] not null: %+v", empty)
	}

	// Only the nearest few are listed.
	var many []store.CalendarDate
	for i := 1; i <= 9; i++ {
		many = append(many, d(string(rune('a'+i)), "expiry", "Expiry", time.Date(2026, 3, 10+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02")))
	}
	top := SummarizeHADates(many, today, 30, 14)
	if top.Expiring.Count != 9 || len(top.Expiring.Next) != 5 || top.Expiring.Next[4].Days != 5 {
		t.Fatalf("top = %+v", top.Expiring)
	}
}
