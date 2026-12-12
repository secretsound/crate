package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/crate-docs/crate/internal/store"
)

const matchSystem = `You file one document into the user's archive. Reply with a single JSON object and no markdown.
Use only the document text. For each requested field pick the best fitting option from its candidate list, or, only when none fits, propose one new option.
Never repeat a candidate as a new option. Names must be short and the way a person would write them (a company name, a tag word, a document kind).
Give every answer a confidence between 0 and 1. Leave a field out when you cannot tell.
JSON shape: {"<field>": {"picks": [{"name": "<candidate exactly as listed>", "confidence": 0.9}], "new": [{"name": "<new option>", "confidence": 0.6}]}}`

const maxLLMPerMultiTarget = 3

// matchAsk is one field the language model is asked about.
type matchAsk struct {
	spec       targetSpec
	candidates []optionRef     // top N shown to the model
	all        []optionRef     // everything that exists, to validate picks
	haveNames  map[string]bool // normalized names already on the document
	room       int             // how many it may return
}

// llmPick is a decision the language model made.
type llmPick struct {
	spec targetSpec
	opt  *optionRef // nil when the option is new
	name string
	conf float64
	typ  string // entity type for a new entity
}

func (p llmPick) isNew() bool { return p.opt == nil }

func (p llmPick) suggestion() store.Suggestion {
	v := matchValue{Name: p.name}
	field := newOptionField(p.spec, p.name)
	if p.opt != nil {
		v.ID = p.opt.ID
		field = optionField(p.spec, p.opt.ID)
	} else {
		v.New, v.Type = true, p.typ
	}
	val, _ := json.Marshal(v)
	conf := p.conf
	return store.Suggestion{
		Field: field, Value: val, Label: p.name, Confidence: &conf,
		Status: "pending", Source: SourceLLM, Target: p.spec.name, IsNew: p.opt == nil,
	}
}

func (p llmPick) item() MatchItem {
	it := MatchItem{
		Target: p.spec.name, Name: p.name, Score: round3(p.conf), Source: SourceLLM,
		Action: ActionSuggested, Field: newOptionField(p.spec, p.name),
	}
	if p.opt != nil {
		it.OptionID, it.Field = p.opt.ID, optionField(p.spec, p.opt.ID)
	} else {
		it.Action = ActionNew
	}
	return it
}

// askLanguageModel sends the document excerpt and the best candidates of each
// undecided target to the language model.
func (r *matchRun) askLanguageModel(ctx context.Context, states []*targetState) ([]llmPick, error) {
	m := r.cfg.Matching
	asks := make([]matchAsk, 0, len(states))
	for _, st := range states {
		ranked := append([]scoredOption(nil), st.scored...)
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].Score != ranked[j].Score {
				return ranked[i].Score > ranked[j].Score
			}
			if ranked[i].NameScore != ranked[j].NameScore {
				return ranked[i].NameScore > ranked[j].NameScore
			}
			return ranked[i].Name < ranked[j].Name
		})
		ask := matchAsk{spec: st.spec, haveNames: map[string]bool{}, room: 1}
		for _, o := range st.options {
			if st.have[o.ID] {
				ask.haveNames[normName(o.Name)] = true
			} else if !r.dismiss[optionField(st.spec, o.ID)] {
				ask.all = append(ask.all, o)
			}
		}
		for i, o := range ranked {
			if i >= m.MaxCandidates {
				break
			}
			ask.candidates = append(ask.candidates, o.optionRef)
		}
		if st.spec.multi {
			ask.room = max(0, min(maxLLMPerMultiTarget, st.spec.cap-len(st.have)))
		}
		if ask.room > 0 {
			asks = append(asks, ask)
		}
	}
	if len(asks) == 0 {
		return nil, nil
	}
	call := buildMatchPrompt(r.doc.Title, r.doc.OriginalFilename, r.text, asks, m.AllowCreateNew)
	raw, err := r.lang.Complete(ctx, call)
	if err != nil {
		return nil, err
	}
	picks, err := parseMatchReply(raw, asks, m.AllowCreateNew, r.dismiss)
	if err != nil {
		return nil, err
	}
	return picks, nil
}

func buildMatchPrompt(title, filename, text string, asks []matchAsk, allowNew bool) Completion {
	var b strings.Builder
	fmt.Fprintf(&b, "Document: %s (%s)\n\nText:\n%s\n\nFields:\n", oneLine(title), oneLine(filename), clip(text, 6000))
	for _, a := range asks {
		how := "choose at most one"
		if a.spec.multi {
			how = fmt.Sprintf("choose up to %d", a.room)
		}
		creates := a.spec.canCreate && allowNew
		fmt.Fprintf(&b, "- %q (%s", a.spec.name, how)
		if creates {
			b.WriteString("; you may propose a new option if none fits")
		} else {
			b.WriteString("; existing options only")
		}
		b.WriteString("). Candidates: ")
		if len(a.candidates) == 0 {
			b.WriteString("(none yet)")
		}
		for i, c := range a.candidates {
			if i > 0 {
				b.WriteString("; ")
			}
			b.WriteString(oneLine(c.Name))
		}
		if a.spec.name == store.MatchEntity && creates {
			fmt.Fprintf(&b, ". A new entity needs a \"type\" of: %s", strings.Join(store.EntityTypes, ", "))
		}
		b.WriteString("\n")
	}
	return Completion{System: matchSystem, Messages: []Message{{Role: "user", Content: b.String()}}, JSON: true, MaxTokens: 700}
}

type replyOption struct {
	Name       string   `json:"name"`
	Confidence *float64 `json:"confidence"`
	Type       string   `json:"type"`
}

type replyTarget struct {
	Picks []replyOption `json:"picks"`
	New   []replyOption `json:"new"`
}

// parseMatchReply validates the model's answer against what exists. Names it
// calls new but that already exist become picks; names it calls picks but that
// do not exist become proposals (when allowed). Anything the document already
// has or the user dismissed is dropped, and the per-target limits apply.
func parseMatchReply(raw string, asks []matchAsk, allowNew bool, dismissed map[string]bool) ([]llmPick, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(extractJSON(raw)), &top); err != nil {
		return nil, errors.New("the language model did not return JSON")
	}
	var out []llmPick
	for _, ask := range asks {
		rawT, ok := top[ask.spec.name]
		if !ok {
			continue
		}
		var rt replyTarget
		if err := json.Unmarshal(rawT, &rt); err != nil {
			continue
		}
		byName := map[string]*optionRef{}
		for i := range ask.all {
			byName[normName(ask.all[i].Name)] = &ask.all[i]
		}
		var cands []llmPick
		seen := map[string]bool{}
		add := func(o replyOption) {
			name := strings.TrimSpace(o.Name)
			if name == "" || len(name) > 120 || strings.ContainsAny(name, "\n\r") {
				return
			}
			conf := 0.5
			if o.Confidence != nil {
				conf = clamp01(*o.Confidence)
			}
			if conf < llmMinConfidence {
				return
			}
			key := normName(name)
			if seen[key] {
				return
			}
			if opt := byName[key]; opt != nil {
				if dismissed[optionField(ask.spec, opt.ID)] {
					return
				}
				seen[key] = true
				cands = append(cands, llmPick{spec: ask.spec, opt: opt, name: opt.Name, conf: conf})
				return
			}
			// Not an existing, still-available option. It may exist but
			// already be on the document.
			if ask.has(key) {
				return
			}
			if !ask.spec.canCreate || !allowNew || dismissed[newOptionField(ask.spec, name)] {
				return
			}
			typ := ""
			if ask.spec.name == store.MatchEntity {
				typ = strings.ToLower(strings.TrimSpace(o.Type))
				if !slices.Contains(store.EntityTypes, typ) {
					typ = "other"
				}
			}
			seen[key] = true
			cands = append(cands, llmPick{spec: ask.spec, name: name, conf: conf, typ: typ})
		}
		for _, o := range rt.Picks {
			add(o)
		}
		for _, o := range rt.New {
			add(o)
		}
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].conf != cands[j].conf {
				return cands[i].conf > cands[j].conf
			}
			return !cands[i].isNew() && cands[j].isNew()
		})
		if len(cands) > ask.room {
			cands = cands[:ask.room]
		}
		out = append(out, cands...)
	}
	return out, nil
}

// has reports whether an option with this normalized name is already on the
// document (it is then absent from all).
func (a matchAsk) has(key string) bool {
	return a.haveNames[key]
}
