package notify

import (
	"testing"
	"time"
)

func TestQuietHours(t *testing.T) {
	q := QuietHours{Enabled: true, Start: "22:00", End: "07:00", Timezone: "UTC"}
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (QuietHours{Start: "25:00", End: "07:00"}).Validate(); err == nil {
		t.Fatal("expected bad clock")
	}
	inside := time.Date(2026, 6, 15, 23, 30, 0, 0, time.UTC)
	until, ok := q.Until(inside)
	if !ok || !until.Equal(time.Date(2026, 6, 16, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("overnight window: ok=%v until=%s", ok, until)
	}
	morning := time.Date(2026, 6, 16, 6, 0, 0, 0, time.UTC)
	until, ok = q.Until(morning)
	if !ok || until.Hour() != 7 {
		t.Fatalf("early morning: ok=%v until=%s", ok, until)
	}
	day := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if _, ok := q.Until(day); ok {
		t.Fatal("midday should not be quiet")
	}
	off := q
	off.Enabled = false
	if _, ok := off.Until(inside); ok {
		t.Fatal("disabled window should not be quiet")
	}

	daytime := QuietHours{Enabled: true, Start: "09:00", End: "17:00", Timezone: "UTC"}
	until, ok = daytime.Until(time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC))
	if !ok || until.Hour() != 17 {
		t.Fatalf("day window: ok=%v until=%s", ok, until)
	}
}
