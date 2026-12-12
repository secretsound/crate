package smart

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Cadence is how often a recurring series of documents arrives.
type Cadence string

// Supported cadences.
const (
	Monthly   Cadence = "monthly"
	Quarterly Cadence = "quarterly"
	Yearly    Cadence = "yearly"
)

// Gap detection tuning. Everything is a heuristic and errs on the side of
// saying nothing: a series needs a history before it can have a gap.
const (
	// MinOccurrences is how many distinct periods a series needs.
	MinOccurrences = 3
	// lookbackMonths limits how far back a missing period is reported.
	lookbackMonths = 36
	// minFit is the share of intervals that must look like the cadence.
	minFit = 0.75
	// A renewal is only reported while the expiry is this recent.
	renewalWindowDays = 540
	renewalGraceDays  = 7
)

// Occurrence is one document in a series, dated to the day.
type Occurrence struct {
	DocID string
	Title string
	Date  time.Time
}

// Series is the documents of one From (and Kind, when set).
type Series struct {
	CorrespondentID string
	Correspondent   string
	KindID          string
	Kind            string
	Docs            []Occurrence
}

// GapKind separates missing periods from missing renewals.
const (
	GapPeriod  = "period"
	GapRenewal = "renewal"
)

// Gap is one finding. Periods are month IDs ("2025-03") of the missing
// slots; Title and Summary are English fallbacks for notifications and the
// web app composes localized text from the structured fields.
type Gap struct {
	Kind            string   `json:"kind"`
	Key             string   `json:"key"`
	CorrespondentID string   `json:"correspondentId"`
	Correspondent   string   `json:"correspondent"`
	KindID          string   `json:"kindId"`
	KindName        string   `json:"kindName"`
	Cadence         Cadence  `json:"cadence"`
	Year            int      `json:"year"`
	Periods         []string `json:"periods"`
	// Present is how many periods of the series have a document.
	Present int `json:"present"`
	// Expected is the expiry date of a missing renewal (YYYY-MM-DD).
	Expected string `json:"expected"`
	// FieldName is the expiry field of a missing renewal.
	FieldName string `json:"fieldName"`
	LastDocID string `json:"lastDocId"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
}

func monthIndex(t time.Time) int { return t.Year()*12 + int(t.Month()) - 1 }

func monthID(idx int) string { return fmt.Sprintf("%04d-%02d", idx/12, idx%12+1) }

func monthStart(idx int) time.Time {
	return time.Date(idx/12, time.Month(idx%12+1), 1, 0, 0, 0, 0, time.UTC)
}

func monthEnd(idx int) time.Time { return monthStart(idx+1).AddDate(0, 0, -1) }

func day(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func (c Cadence) months() int {
	switch c {
	case Quarterly:
		return 3
	case Yearly:
		return 12
	}
	return 1
}

// tolerance is how many months an interval may drift from a whole number of
// cadence steps (statements rarely land in exactly the same month).
func (c Cadence) tolerance() int {
	if c == Monthly {
		return 0
	}
	return 1
}

func (c Cadence) grace() int {
	switch c {
	case Quarterly:
		return 21
	case Yearly:
		return 30
	}
	return 10
}

// maxTrailing is how many consecutive missing periods at the end still count
// as "something is missing"; more than that and the series has most likely
// ended (closed account, cancelled subscription).
func (c Cadence) maxTrailing() int {
	switch c {
	case Quarterly:
		return 2
	case Yearly:
		return 1
	}
	return 3
}

// maxSpan is the longest interval, in cadence steps, that still counts as the
// same series with periods missing. Longer pauses mean the series restarted.
func (c Cadence) maxSpan() int {
	switch c {
	case Quarterly:
		return 4
	case Yearly:
		return 3
	}
	return 6
}

// steps returns how many cadence steps an interval of d months spans, or 0
// when it does not look like a multiple of the cadence.
func (c Cadence) steps(d int) int {
	m := c.months()
	n := (d + m/2) / m
	if n < 1 || n > c.maxSpan() {
		return 0
	}
	diff := d - n*m
	if diff < 0 {
		diff = -diff
	}
	if diff > c.tolerance() {
		return 0
	}
	return n
}

// distinctMonths returns the sorted, de-duplicated month indexes of docs.
func distinctMonths(docs []Occurrence) []int {
	seen := map[int]bool{}
	var out []int
	for _, d := range docs {
		i := monthIndex(d.Date)
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	sort.Ints(out)
	return out
}

// InferCadence decides whether the sorted, distinct month indexes form a
// monthly, quarterly or yearly series. It needs MinOccurrences periods and
// intervals that mostly look like the cadence.
func InferCadence(periods []int) (Cadence, bool) {
	if len(periods) < MinOccurrences {
		return "", false
	}
	deltas := make([]int, 0, len(periods)-1)
	for i := 1; i < len(periods); i++ {
		deltas = append(deltas, periods[i]-periods[i-1])
	}
	sorted := append([]int(nil), deltas...)
	sort.Ints(sorted)
	median := sorted[(len(sorted)-1)/2]
	var c Cadence
	switch {
	case median == 1:
		c = Monthly
	case median == 3:
		c = Quarterly
	case median >= 11 && median <= 13:
		c = Yearly
	default:
		return "", false
	}
	fit := 0
	for _, d := range deltas {
		if c.steps(d) > 0 {
			fit++
		}
	}
	if float64(fit)/float64(len(deltas)) < minFit {
		return "", false
	}
	return c, true
}

// DetectPeriodGaps finds missing periods in each series. today decides which
// future-looking slots are already overdue.
func DetectPeriodGaps(series []Series, today time.Time) []Gap {
	today = day(today)
	var out []Gap
	for _, s := range series {
		periods := distinctMonths(s.Docs)
		cad, ok := InferCadence(periods)
		if !ok {
			continue
		}
		var missing []int
		step := cad.months()
		for i := 1; i < len(periods); i++ {
			n := cad.steps(periods[i] - periods[i-1])
			for j := 1; j < n; j++ {
				missing = append(missing, periods[i-1]+j*step)
			}
		}
		// Slots after the last document that are already overdue.
		last := periods[len(periods)-1]
		var trailing []int
		for j := 1; ; j++ {
			slot := last + j*step
			if !today.After(monthEnd(slot).AddDate(0, 0, cad.grace())) {
				break
			}
			trailing = append(trailing, slot)
			if j > 24 {
				break
			}
		}
		if len(trailing) <= cad.maxTrailing() {
			missing = append(missing, trailing...)
		}
		oldest := monthIndex(today) - lookbackMonths
		byYear := map[int][]int{}
		for _, m := range missing {
			if m >= oldest {
				byYear[m/12] = append(byYear[m/12], m)
			}
		}
		lastDoc := latest(s.Docs)
		for year, slots := range byYear {
			sort.Ints(slots)
			g := Gap{
				Kind: GapPeriod, CorrespondentID: s.CorrespondentID, Correspondent: s.Correspondent,
				KindID: s.KindID, KindName: s.Kind, Cadence: cad, Year: year, Present: len(periods),
				LastDocID: lastDoc.DocID,
				Key:       fmt.Sprintf("period:%s:%s:%d", orDash(s.CorrespondentID), orDash(s.KindID), year),
			}
			for _, m := range slots {
				g.Periods = append(g.Periods, monthID(m))
			}
			g.Title, g.Summary = periodText(g)
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func latest(docs []Occurrence) Occurrence {
	var best Occurrence
	for i, d := range docs {
		if i == 0 || d.Date.After(best.Date) {
			best = d
		}
	}
	return best
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func seriesName(g Gap) string {
	what := "Documents"
	if g.KindName != "" {
		what = g.KindName
	}
	if g.Correspondent != "" {
		return what + " from " + g.Correspondent
	}
	return what
}

func periodText(g Gap) (title, summary string) {
	labels := make([]string, len(g.Periods))
	for i, p := range g.Periods {
		labels[i] = periodLabel(p, g.Cadence)
	}
	name := seriesName(g)
	title = fmt.Sprintf("%s: missing %s", name, strings.Join(labels, ", "))
	summary = fmt.Sprintf("%s: they arrive %s (%d on file), but nothing was found for %s.",
		name, string(g.Cadence), g.Present, strings.Join(labels, ", "))
	return title, summary
}

func periodLabel(id string, c Cadence) string {
	t, err := time.Parse("2006-01", id)
	if err != nil {
		return id
	}
	if c == Yearly {
		return fmt.Sprintf("%d", t.Year())
	}
	return t.Format("January 2006")
}

// ExpiryDoc is a document with an expiry date.
type ExpiryDoc struct {
	DocID   string
	Title   string
	Expiry  time.Time
	DocDate time.Time
}

// RenewalSeries is one expiry field of one From and Kind. AllDocs holds the
// dates of every document of the group, with or without the field, so that a
// newer document counts as a renewal even when its expiry was not extracted.
type RenewalSeries struct {
	CorrespondentID string
	Correspondent   string
	KindID          string
	Kind            string
	FieldKey        string
	FieldName       string
	Docs            []ExpiryDoc
	AllDocs         []Occurrence
}

// DetectRenewalGaps reports series whose latest expiry has passed with no
// newer document: "Car insurance renewal missing". At least two distinct
// expiry dates are required so one-off documents do not count.
func DetectRenewalGaps(series []RenewalSeries, today time.Time) []Gap {
	today = day(today)
	var out []Gap
	for _, s := range series {
		distinct := map[string]bool{}
		var holder ExpiryDoc
		for i, d := range s.Docs {
			distinct[d.Expiry.Format("2006-01-02")] = true
			if i == 0 || d.Expiry.After(holder.Expiry) {
				holder = d
			}
		}
		if len(distinct) < 2 {
			continue
		}
		exp := day(holder.Expiry)
		if !today.After(exp.AddDate(0, 0, renewalGraceDays)) || today.Sub(exp) > renewalWindowDays*24*time.Hour {
			continue
		}
		renewed := false
		for _, d := range s.AllDocs {
			if d.DocID != holder.DocID && day(d.Date).After(day(holder.DocDate).AddDate(0, 0, 30)) {
				renewed = true
				break
			}
		}
		if renewed {
			continue
		}
		g := Gap{
			Kind: GapRenewal, CorrespondentID: s.CorrespondentID, Correspondent: s.Correspondent,
			KindID: s.KindID, KindName: s.Kind, Year: exp.Year(), Present: len(distinct),
			Expected: exp.Format("2006-01-02"), FieldName: s.FieldName, LastDocID: holder.DocID,
			Key: fmt.Sprintf("renewal:%s:%s:%s", orDash(s.CorrespondentID), orDash(s.KindID), s.FieldKey),
		}
		name := seriesName(g)
		if g.KindName != "" && g.Correspondent == "" {
			name = g.KindName
		}
		g.Title = fmt.Sprintf("%s: renewal missing", name)
		g.Summary = fmt.Sprintf("%s ran out on %s and no newer document has arrived.", holder.Title, g.Expected)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
