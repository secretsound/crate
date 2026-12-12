package smart

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func d(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }

// monthly builds one document per listed month index offset from start.
func docsAt(start time.Time, steps ...int) []Occurrence {
	var out []Occurrence
	for i, s := range steps {
		out = append(out, Occurrence{DocID: fmt.Sprintf("d%d", i), Title: fmt.Sprintf("Doc %d", i), Date: start.AddDate(0, s, 3)})
	}
	return out
}

func TestInferCadence(t *testing.T) {
	m := func(offsets ...int) []int {
		base := monthIndex(d(2024, 1, 1))
		out := make([]int, len(offsets))
		for i, o := range offsets {
			out[i] = base + o
		}
		return out
	}
	tests := []struct {
		name string
		in   []int
		want Cadence
		ok   bool
	}{
		{"monthly", m(0, 1, 2, 3, 4), Monthly, true},
		{"monthly with a hole", m(0, 1, 3, 4, 5), Monthly, true},
		{"quarterly", m(0, 3, 6, 9), Quarterly, true},
		{"quarterly with a hole", m(0, 3, 9, 12), Quarterly, true},
		{"quarterly drifting a month", m(0, 3, 7, 9), Quarterly, true},
		{"yearly", m(0, 12, 24), Yearly, true},
		{"yearly drifting", m(0, 11, 24, 36), Yearly, true},
		{"too few", m(0, 1), "", false},
		{"every other month is not supported", m(0, 2, 4, 6), "", false},
		{"irregular", m(0, 1, 9, 10, 25), "", false},
	}
	for _, tc := range tests {
		got, ok := InferCadence(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: got %q %v, want %q %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMonthlyMissingMonth(t *testing.T) {
	// Chase statements for 2025 except March.
	s := Series{CorrespondentID: "c1", Correspondent: "Chase", KindID: "k1", Kind: "Statement",
		Docs: docsAt(d(2025, 1, 1), 0, 1, 3, 4, 5, 6)}
	gaps := DetectPeriodGaps([]Series{s}, d(2025, 7, 20))
	if len(gaps) != 1 {
		t.Fatalf("gaps = %+v", gaps)
	}
	g := gaps[0]
	if g.Kind != GapPeriod || g.Year != 2025 || len(g.Periods) != 1 || g.Periods[0] != "2025-03" || g.Cadence != Monthly {
		t.Fatalf("gap = %+v", g)
	}
	if !strings.Contains(g.Title, "Chase") || !strings.Contains(g.Title, "March 2025") {
		t.Errorf("title = %q", g.Title)
	}
	if g.Key != "period:c1:k1:2025" {
		t.Errorf("key = %q", g.Key)
	}
}

func TestMonthlyOverdueTrailing(t *testing.T) {
	s := Series{CorrespondentID: "c1", Correspondent: "Chase", Docs: docsAt(d(2025, 1, 1), 0, 1, 2, 3)}
	// April's statement is still expected in early May (grace period).
	if g := DetectPeriodGaps([]Series{s}, d(2025, 5, 5)); len(g) != 0 {
		t.Errorf("early: %+v", g)
	}
	// By mid May, May's slot is not due but April's is, since the last doc is April? Docs end April (index 3).
	gaps := DetectPeriodGaps([]Series{s}, d(2025, 6, 20))
	if len(gaps) != 1 || len(gaps[0].Periods) != 1 || gaps[0].Periods[0] != "2025-05" {
		t.Fatalf("gaps = %+v", gaps)
	}
}

func TestStoppedSeriesIsNotNagged(t *testing.T) {
	// A closed account: the last statement is long ago.
	s := Series{CorrespondentID: "c1", Correspondent: "Old Bank", Docs: docsAt(d(2023, 1, 1), 0, 1, 2, 3, 4)}
	if g := DetectPeriodGaps([]Series{s}, d(2025, 6, 1)); len(g) != 0 {
		t.Errorf("gaps = %+v", g)
	}
}

func TestQuarterlyAndYearly(t *testing.T) {
	q := Series{CorrespondentID: "c2", Correspondent: "Insurer", Docs: docsAt(d(2024, 1, 1), 0, 3, 9, 12)}
	gaps := DetectPeriodGaps([]Series{q}, d(2025, 2, 1))
	if len(gaps) != 1 || gaps[0].Year != 2024 || gaps[0].Periods[0] != "2024-07" || gaps[0].Cadence != Quarterly {
		t.Fatalf("quarterly = %+v", gaps)
	}
	y := Series{CorrespondentID: "c3", Correspondent: "Tax Office", Docs: docsAt(d(2022, 3, 1), 0, 12, 24)}
	gaps = DetectPeriodGaps([]Series{y}, d(2025, 6, 1))
	if len(gaps) != 1 || gaps[0].Periods[0] != "2025-03" || gaps[0].Cadence != Yearly {
		t.Fatalf("yearly = %+v", gaps)
	}
	if !strings.Contains(gaps[0].Title, "2025") {
		t.Errorf("title = %q", gaps[0].Title)
	}
	// Not due yet.
	if g := DetectPeriodGaps([]Series{y}, d(2025, 3, 20)); len(g) != 0 {
		t.Errorf("not due: %+v", g)
	}
}

func TestTooFewOccurrences(t *testing.T) {
	s := Series{CorrespondentID: "c1", Docs: docsAt(d(2025, 1, 1), 0, 2)}
	if g := DetectPeriodGaps([]Series{s}, d(2025, 9, 1)); len(g) != 0 {
		t.Errorf("gaps = %+v", g)
	}
}

func TestSeveralDocsInAMonthCountOnce(t *testing.T) {
	docs := docsAt(d(2025, 1, 1), 0, 0, 1, 1, 2, 3)
	if got := len(distinctMonths(docs)); got != 4 {
		t.Fatalf("distinct = %d", got)
	}
}

func TestGapsSplitPerYear(t *testing.T) {
	s := Series{CorrespondentID: "c1", Correspondent: "Utility", Docs: docsAt(d(2024, 1, 1), 0, 1, 2, 4, 5, 6, 7, 8, 10, 11, 12, 13)}
	gaps := DetectPeriodGaps([]Series{s}, d(2025, 3, 1))
	years := map[int][]string{}
	for _, g := range gaps {
		years[g.Year] = g.Periods
	}
	if len(years[2024]) != 2 || years[2024][0] != "2024-04" || years[2024][1] != "2024-10" || len(years) != 1 {
		t.Fatalf("years = %v", years)
	}
}

func renewal(docs ...ExpiryDoc) RenewalSeries {
	rs := RenewalSeries{CorrespondentID: "c9", Correspondent: "Allstate", KindID: "k9", Kind: "Car insurance", FieldKey: "expiry_date", FieldName: "Expiry date", Docs: docs}
	for _, ed := range docs {
		rs.AllDocs = append(rs.AllDocs, Occurrence{DocID: ed.DocID, Title: ed.Title, Date: ed.DocDate})
	}
	return rs
}

func TestMissingRenewal(t *testing.T) {
	rs := renewal(
		ExpiryDoc{DocID: "a", Title: "Policy 2023", Expiry: d(2024, 3, 31), DocDate: d(2023, 4, 2)},
		ExpiryDoc{DocID: "b", Title: "Policy 2024", Expiry: d(2025, 3, 31), DocDate: d(2024, 4, 1)},
	)
	today := d(2025, 5, 1)
	gaps := DetectRenewalGaps([]RenewalSeries{rs}, today)
	if len(gaps) != 1 {
		t.Fatalf("gaps = %+v", gaps)
	}
	g := gaps[0]
	if g.Kind != GapRenewal || g.Expected != "2025-03-31" || g.LastDocID != "b" || g.Key != "renewal:c9:k9:expiry_date" {
		t.Fatalf("gap = %+v", g)
	}
	if !strings.Contains(g.Title, "renewal missing") {
		t.Errorf("title = %q", g.Title)
	}

	// A newer policy arrives: nothing is missing any more.
	rs.AllDocs = append(rs.AllDocs, Occurrence{DocID: "c", Title: "Policy 2025", Date: d(2025, 4, 10)})
	if g := DetectRenewalGaps([]RenewalSeries{rs}, today); len(g) != 0 {
		t.Errorf("renewed: %+v", g)
	}
}

func TestRenewalNotYetDueOrTooOld(t *testing.T) {
	mk := func(exp time.Time) RenewalSeries {
		return renewal(
			ExpiryDoc{DocID: "a", Title: "Old", Expiry: exp.AddDate(-1, 0, 0), DocDate: exp.AddDate(-2, 0, 1)},
			ExpiryDoc{DocID: "b", Title: "New", Expiry: exp, DocDate: exp.AddDate(-1, 0, 1)},
		)
	}
	today := d(2025, 6, 1)
	if g := DetectRenewalGaps([]RenewalSeries{mk(d(2025, 8, 1))}, today); len(g) != 0 {
		t.Errorf("future: %+v", g)
	}
	if g := DetectRenewalGaps([]RenewalSeries{mk(d(2025, 5, 30))}, today); len(g) != 0 {
		t.Errorf("inside grace: %+v", g)
	}
	if g := DetectRenewalGaps([]RenewalSeries{mk(d(2022, 1, 1))}, today); len(g) != 0 {
		t.Errorf("ancient: %+v", g)
	}
	one := renewal(ExpiryDoc{DocID: "a", Title: "Only", Expiry: d(2025, 1, 1), DocDate: d(2024, 1, 1)})
	if g := DetectRenewalGaps([]RenewalSeries{one}, today); len(g) != 0 {
		t.Errorf("single: %+v", g)
	}
}
