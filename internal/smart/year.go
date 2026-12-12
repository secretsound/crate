package smart

import (
	"math"
	"sort"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Count is a named tally.
type Count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Amount is a named sum of money.
type Amount struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	Count  int     `json:"count"`
}

// CurrencyTotal is the spend in one currency.
type CurrencyTotal struct {
	Currency string  `json:"currency"`
	Amount   float64 `json:"amount"`
	Count    int     `json:"count"`
}

// Streak is a run of consecutive days with at least one new document.
type Streak struct {
	Days int    `json:"days"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// Spend summarises money fields in one currency (the one used most).
type Spend struct {
	Currency   string          `json:"currency"`
	Total      float64         `json:"total"`
	Documents  int             `json:"documents"`
	ByMonth    [12]float64     `json:"byMonth"`
	ByKind     []Amount        `json:"byKind"`
	BySender   []Amount        `json:"bySender"`
	ByCategory []Amount        `json:"byCategory"`
	Currencies []CurrencyTotal `json:"currencies"`
}

// YearReview is the data behind /year-in-review/:year.
type YearReview struct {
	Year           int     `json:"year"`
	DocumentsAdded int     `json:"documentsAdded"`
	ByMonth        [12]int `json:"byMonth"`
	BusiestMonth   int     `json:"busiestMonth"` // 1-12, 0 when nothing was added
	ActiveDays     int     `json:"activeDays"`
	LongestStreak  Streak  `json:"longestStreak"`
	TopSenders     []Count `json:"topSenders"`
	TopKinds       []Count `json:"topKinds"`
	Spend          *Spend  `json:"spend"`
	GapsResolved   int     `json:"gapsResolved"`
}

const topN = 8

// BuildYearReview aggregates documents for one calendar year (UTC). Counts
// cover documents added in the year; spend covers documents dated in it.
func BuildYearReview(year int, docs []*store.YearDoc, gapsResolved int) YearReview {
	r := YearReview{Year: year, GapsResolved: gapsResolved, TopSenders: []Count{}, TopKinds: []Count{}}
	days := map[time.Time]bool{}
	senders, kinds := map[string]int{}, map[string]int{}
	for _, d := range docs {
		if d.Added.UTC().Year() != year {
			continue
		}
		r.DocumentsAdded++
		r.ByMonth[d.Added.UTC().Month()-1]++
		days[d.Added.UTC().Truncate(24*time.Hour)] = true
		if d.Sender != "" {
			senders[d.Sender]++
		}
		if d.Kind != "" {
			kinds[d.Kind]++
		}
	}
	r.ActiveDays = len(days)
	best := 0
	for m, n := range r.ByMonth {
		if n > best {
			best, r.BusiestMonth = n, m+1
		}
	}
	r.LongestStreak = longestStreak(days)
	r.TopSenders = topCounts(senders)
	r.TopKinds = topCounts(kinds)
	r.Spend = buildSpend(year, docs)
	return r
}

func longestStreak(days map[time.Time]bool) Streak {
	if len(days) == 0 {
		return Streak{}
	}
	list := make([]time.Time, 0, len(days))
	for d := range days {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Before(list[j]) })
	var best Streak
	start, prev := list[0], list[0]
	run := 1
	flush := func() {
		if run > best.Days {
			best = Streak{Days: run, From: start.Format("2006-01-02"), To: prev.Format("2006-01-02")}
		}
	}
	for _, d := range list[1:] {
		if d.Sub(prev) == 24*time.Hour {
			run++
		} else {
			flush()
			start, run = d, 1
		}
		prev = d
	}
	flush()
	return best
}

func topCounts(m map[string]int) []Count {
	out := make([]Count, 0, len(m))
	for k, v := range m {
		out = append(out, Count{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}

func topAmounts(m map[string]*Amount) []Amount {
	out := make([]Amount, 0, len(m))
	for k, v := range m {
		v.Name, v.Amount = k, round2(v.Amount)
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Amount != out[j].Amount {
			return out[i].Amount > out[j].Amount
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > topN {
		out = out[:topN]
	}
	return out
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// buildSpend sums money fields of documents dated in year. Mixed currencies
// are never added together: the breakdowns use the most common currency and
// the others are listed in Currencies. It returns nil without money fields.
func buildSpend(year int, docs []*store.YearDoc) *Spend {
	totals := map[string]*CurrencyTotal{}
	for _, d := range docs {
		if d.Date.UTC().Year() != year {
			continue
		}
		for cur, amt := range d.Spend {
			t := totals[cur]
			if t == nil {
				t = &CurrencyTotal{Currency: cur}
				totals[cur] = t
			}
			t.Amount += amt
			t.Count++
		}
	}
	if len(totals) == 0 {
		return nil
	}
	var all []CurrencyTotal
	for _, t := range totals {
		t.Amount = round2(t.Amount)
		all = append(all, *t)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Count != all[j].Count {
			return all[i].Count > all[j].Count
		}
		return all[i].Currency < all[j].Currency
	})
	s := &Spend{Currency: all[0].Currency, Currencies: all, Total: all[0].Amount, Documents: all[0].Count}
	kinds, senders, cats := map[string]*Amount{}, map[string]*Amount{}, map[string]*Amount{}
	add := func(m map[string]*Amount, key string, amt float64) {
		if key == "" {
			return
		}
		a := m[key]
		if a == nil {
			a = &Amount{}
			m[key] = a
		}
		a.Amount += amt
		a.Count++
	}
	for _, d := range docs {
		amt, ok := d.Spend[s.Currency]
		if !ok || d.Date.UTC().Year() != year {
			continue
		}
		s.ByMonth[d.Date.UTC().Month()-1] += amt
		add(kinds, d.Kind, amt)
		add(senders, d.Sender, amt)
		for _, tag := range d.Tags {
			add(cats, tag, amt)
		}
	}
	for i := range s.ByMonth {
		s.ByMonth[i] = round2(s.ByMonth[i])
	}
	s.ByKind, s.BySender, s.ByCategory = topAmounts(kinds), topAmounts(senders), topAmounts(cats)
	return s
}
