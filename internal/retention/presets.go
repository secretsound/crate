package retention

import (
	"context"
	"fmt"
	"strings"

	"github.com/crate-docs/crate/internal/store"
)

// Disclaimer accompanies every preset. The periods are rough, commonly cited
// minimums for ordinary households and small businesses.
const Disclaimer = "General guidance only, not legal or tax advice. Rules differ by situation and change over time; check with the tax authority or an adviser before relying on them."

// PresetRule is one line of a preset.
type PresetRule struct {
	Kind      string `json:"kind"`
	KeepYears int    `json:"keepYears"`
	Basis     string `json:"basis"`
	Action    string `json:"action"`
	Paper     string `json:"paper"`
	Note      string `json:"note"`
}

// Preset is a set of rules for one country.
type Preset struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Disclaimer string       `json:"disclaimer"`
	Rules      []PresetRule `json:"rules"`
}

func rule(kind string, years int, paper, note string) PresetRule {
	return PresetRule{Kind: kind, KeepYears: years, Basis: store.RetentionBasisDocumentDate, Action: store.RetentionReview, Paper: paper, Note: note}
}

// permanent records are never expired; they only get the paper default.
func permanent(kind, note string) PresetRule {
	return PresetRule{Kind: kind, Basis: store.RetentionBasisDocumentDate, Action: store.RetentionReview, Paper: store.PaperKeepOriginal, Note: note}
}

// Presets returns the built-in jurisdiction presets.
func Presets() []Preset {
	common := []PresetRule{
		permanent("Deed", "Property deeds are kept for as long as you own the property, and usually longer."),
		permanent("Birth certificate", "Original certificates are hard to replace."),
		permanent("Passport", "Keep the original."),
		permanent("Will", "Keep the signed original."),
	}
	build := func(id, name string, rules ...PresetRule) Preset {
		return Preset{ID: id, Name: name, Disclaimer: Disclaimer, Rules: append(append([]PresetRule{}, rules...), common...)}
	}
	return []Preset{
		build("us", "United States",
			rule("Tax return", 7, store.PaperKeepOriginal, "The IRS commonly cites 3 years, up to 7 for some claims."),
			rule("Receipt", 3, store.PaperShredOK, "Keep longer for big purchases, warranties and deductions."),
			rule("Invoice", 7, store.PaperShredOK, ""),
			rule("Bank statement", 7, store.PaperShredOK, ""),
			rule("Payslip", 3, store.PaperShredOK, "Keep until you have checked them against your W-2."),
		),
		build("uk", "United Kingdom",
			rule("Tax return", 6, store.PaperKeepOriginal, "HMRC asks self-employed people to keep records for 5 years after the filing deadline; companies for 6 years."),
			rule("Receipt", 6, store.PaperShredOK, ""),
			rule("Invoice", 6, store.PaperShredOK, ""),
			rule("Bank statement", 6, store.PaperShredOK, ""),
			rule("Payslip", 3, store.PaperShredOK, "Keep P60s and P45s longer."),
		),
		build("de", "Germany",
			rule("Tax return", 10, store.PaperKeepOriginal, "Steuerbescheide are best kept at least 10 years."),
			rule("Invoice", 8, store.PaperShredOK, "Buchungsbelege: 8 years for businesses (§147 AO), 2 years for private craftsmen invoices."),
			rule("Receipt", 8, store.PaperShredOK, "Businesses only; private households can keep them shorter."),
			rule("Bank statement", 8, store.PaperShredOK, ""),
			rule("Contract", 6, store.PaperKeepOriginal, "Handelsbriefe: 6 years after the contract ends."),
			rule("Payslip", 6, store.PaperShredOK, "Keep Lohnsteuerbescheinigungen longer."),
		),
	}
}

// PresetByID finds a preset.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets() {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// ApplyResult tells what applying a preset did.
type ApplyResult struct {
	Created      int `json:"created"`
	Updated      int `json:"updated"`
	Skipped      int `json:"skipped"`
	KindsCreated int `json:"kindsCreated"`
}

// ApplyPreset creates the Kinds a preset mentions (when missing) and their
// policies. Kinds that already have a policy are left alone unless overwrite
// is set. It never switches the daily job on.
func (s *Service) ApplyPreset(ctx context.Context, id string, overwrite bool) (*ApplyResult, error) {
	preset, ok := PresetByID(id)
	if !ok {
		return nil, fmt.Errorf("%w: unknown preset %q", store.ErrInvalidInput, id)
	}
	kinds, err := s.st.ListEntities(ctx, store.DocumentTypes)
	if err != nil {
		return nil, err
	}
	byName := map[string]string{}
	for _, k := range kinds {
		byName[strings.ToLower(k.Name)] = k.ID
	}
	existing, err := s.st.ListRetentionPolicies(ctx)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	for _, p := range existing {
		has[p.DocumentTypeID] = true
	}
	res := &ApplyResult{}
	for _, r := range preset.Rules {
		kindID, ok := byName[strings.ToLower(r.Kind)]
		if !ok {
			k, err := s.st.CreateEntity(ctx, store.DocumentTypes, r.Kind)
			if err != nil {
				return nil, err
			}
			kindID = k.ID
			byName[strings.ToLower(r.Kind)] = kindID
			res.KindsCreated++
		}
		if has[kindID] && !overwrite {
			res.Skipped++
			continue
		}
		if _, err := s.st.PutRetentionPolicy(ctx, store.RetentionPolicy{
			DocumentTypeID: kindID, KeepYears: r.KeepYears, Basis: r.Basis, Action: r.Action, PaperDefault: r.Paper, Note: r.Note,
		}); err != nil {
			return nil, err
		}
		if has[kindID] {
			res.Updated++
		} else {
			res.Created++
		}
	}
	return res, nil
}
