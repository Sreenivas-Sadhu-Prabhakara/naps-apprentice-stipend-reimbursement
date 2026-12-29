package naps

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// This file is the only place a statutory figure lives. Every one of them is a
// default the operator can change under "Rates & rules", and every one carries
// the source it came from. Until the operator confirms the whole set, every
// claim-month packet is stamped DRAFT.

// Category is the apprentice's category in the table under rule 11(1) of the
// Apprenticeship Rules 1992, as substituted by G.S.R. 610(E).
type Category string

// CategoryInfo names a category in the words of the table.
type CategoryInfo struct {
	Code  Category `json:"code"`
	Label string   `json:"label"`
}

// Categories are the seven rows of the rule 11(1) table, in its order.
var Categories = []CategoryInfo{
	{"school-5-9", "School pass-outs (class 5th to class 9th)"},
	{"school-10", "School pass-outs (class 10th)"},
	{"school-12", "School pass-outs (class 12th)"},
	{"nsc", "National or State Certificate holder"},
	{"tech-vocational", "Technician (vocational) apprentice, Vocational Certificate holder, or sandwich course (students from diploma institutions)"},
	{"technician", "Technician apprentice, diploma holder in any stream, or sandwich course (students from degree institutions)"},
	{"graduate", "Graduate apprentice, degree apprentice, or degree in any stream"},
}

// ParseCategory refuses anything that is not one of the seven codes.
func ParseCategory(raw string) (Category, error) {
	c := Category(strings.TrimSpace(raw))
	for _, info := range Categories {
		if info.Code == c {
			return c, nil
		}
	}
	return "", fmt.Errorf("%q is not one of the categories in the rule 11(1) table", raw)
}

// CategoryLabel is the table's wording for a code.
func CategoryLabel(c Category) string {
	for _, info := range Categories {
		if info.Code == c {
			return info.Label
		}
	}
	return string(c)
}

// RateSet is the prescribed minimum monthly stipend for each category, in force
// from one date until the next set starts.
type RateSet struct {
	From    string             `json:"from"` // YYYY-MM-DD
	Amounts map[Category]Paise `json:"amounts"`
	Source  string             `json:"source"`
}

// Params are every statutory or scheme figure the tool computes with.
type Params struct {
	// RateSets: the minimum stipend table. A day before the earliest From has
	// no rate in this tool's data, and is reported as such, never as zero.
	RateSets []RateSet `json:"rateSets"`

	// Year2BP and Year3BP are the increases, in basis points (1000 = 10%), for
	// the second and third years of training. Year3OnYear2 chooses how the
	// third-year increase is read: on the second-year amount (compounded) or on
	// the table amount. The rule's wording allows either; compounding gives the
	// higher minimum and is the default.
	Year2BP      int64 `json:"year2Bp"`
	Year3BP      int64 `json:"year3Bp"`
	Year3OnYear2 bool  `json:"year3OnYear2"`

	// GovShareBP and GovShareCap: the NAPS government share of the monthly
	// stipend, paid by DBT to the apprentice's bank account.
	GovShareBP  int64 `json:"govShareBp"`
	GovShareCap Paise `json:"govShareCap"`

	// SchemeEnd is the last day the NAPS government share is confirmed for.
	// Months after it show no expected government share.
	SchemeEnd string `json:"schemeEnd"`

	// PayByDay: the stipend for a month is to be paid on or before this day of
	// the following month.
	PayByDay int `json:"payByDay"`

	// ClaimWindowDays: how many days after a month ends the operator has to
	// submit it on the portal. 0 means not set: no deadline is shown as met.
	ClaimWindowDays int `json:"claimWindowDays"`
}

// Source notes, shown beside each figure in the interface and the README.
const (
	SourceRates     = "Apprenticeship (Amendment) Rules, 2025, G.S.R. 610(E) dated 3 Sep 2025, rule 11(1) table; in force 11 Sep 2025 (MSDE letter MSDE-1/3/2024-AT, 11 Sep 2025)"
	SourceIncrease  = "G.S.R. 610(E), Format-1 enclosure item (3): 10% increase in the second year and \"further 15 per cent\" in the third year. Whether 15% is on the second-year amount or on the table amount is not stated: check current rules."
	SourceGovShare  = "NAPS-2: 25% of the prescribed stipend, up to Rs 1,500 per apprentice per month, paid by DBT to the apprentice (PIB release PRID 2149336; MSDE NAPS page). How a part month is shared is this tool's own reading: check current rules."
	SourceSchemeEnd = "NAPS-2 interim extension to 30 Sep 2026 or approval of its successor, whichever is first (one secondary source, TeamLease RegTech, 23 Apr 2026). Nothing found on what applies after: check the apprenticeship portal."
	SourcePayBy     = "G.S.R. 610(E), Format-1 enclosure item (12): the stipend for a month is paid on or before the tenth day of the following month."
	SourceWindow    = "No published claim window was found. Enter the deadline the portal shows you, as days after the month ends."
)

// DefaultParams are the figures as verified on 29 Dec 2026. They are a
// starting point, never a substitute for the operator's own check.
func DefaultParams() Params {
	return Params{
		RateSets: []RateSet{{
			From: "2025-09-11",
			Amounts: map[Category]Paise{
				"school-5-9":      680000,
				"school-10":       820000,
				"school-12":       960000,
				"nsc":             960000,
				"tech-vocational": 960000,
				"technician":      1090000,
				"graduate":        1230000,
			},
			Source: SourceRates,
		}},
		Year2BP:         1000,
		Year3BP:         1500,
		Year3OnYear2:    true,
		GovShareBP:      2500,
		GovShareCap:     150000,
		SchemeEnd:       "2026-09-30",
		PayByDay:        10,
		ClaimWindowDays: 0,
	}
}

// Validate refuses figures that cannot be right, so a rate typed as 25 rather
// than 2500 basis points, or a missing category, is stopped at the form.
func (p Params) Validate() error {
	if len(p.RateSets) == 0 {
		return errors.New("there must be at least one minimum-stipend table")
	}
	seen := map[string]bool{}
	for i, set := range p.RateSets {
		if _, err := ParseDay(set.From); err != nil {
			return fmt.Errorf("table %d: %w", i+1, err)
		}
		if seen[set.From] {
			return fmt.Errorf("two tables start on %s", set.From)
		}
		seen[set.From] = true
		for _, info := range Categories {
			amount, ok := set.Amounts[info.Code]
			if !ok || amount <= 0 {
				return fmt.Errorf("the table from %s has no amount for %q", set.From, info.Label)
			}
		}
		for code := range set.Amounts {
			if _, err := ParseCategory(string(code)); err != nil {
				return fmt.Errorf("the table from %s: %w", set.From, err)
			}
		}
	}
	if p.Year2BP < 0 || p.Year2BP > 5000 || p.Year3BP < 0 || p.Year3BP > 5000 {
		return errors.New("a yearly increase must be between 0 and 50 per cent")
	}
	if p.GovShareBP < 0 || p.GovShareBP > 10000 {
		return errors.New("the government share must be between 0 and 100 per cent")
	}
	if p.GovShareCap < 0 {
		return errors.New("the government share cap cannot be negative")
	}
	if _, err := ParseDay(p.SchemeEnd); err != nil {
		return fmt.Errorf("scheme end: %w", err)
	}
	if p.PayByDay < 1 || p.PayByDay > 28 {
		return errors.New("the pay-by day must be between 1 and 28")
	}
	if p.ClaimWindowDays < 0 || p.ClaimWindowDays > 366 {
		return errors.New("the claim window must be between 0 (not set) and 366 days")
	}
	return nil
}

func (p Params) clone() Params {
	q := p
	q.RateSets = make([]RateSet, len(p.RateSets))
	for i, set := range p.RateSets {
		amounts := make(map[Category]Paise, len(set.Amounts))
		for k, v := range set.Amounts {
			amounts[k] = v
		}
		set.Amounts = amounts
		q.RateSets[i] = set
	}
	return q
}

// Normalise sorts the tables by start date.
func (p *Params) Normalise() {
	sort.Slice(p.RateSets, func(i, j int) bool { return p.RateSets[i].From < p.RateSets[j].From })
}

// Fingerprint is a short hash of every figure. An operator's confirmation is
// recorded against it, so changing any figure afterwards lapses the
// confirmation and the packets go back to DRAFT.
func (p Params) Fingerprint() string {
	q := p
	q.RateSets = make([]RateSet, len(p.RateSets)) // a copy: p's own slice is not reordered
	for i, set := range p.RateSets {
		set.Source = "" // a reworded note is not a changed figure
		q.RateSets[i] = set
	}
	q.Normalise()
	raw, _ := json.Marshal(q) // map keys are sorted by encoding/json
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// rateOn finds the table amount for a category on a day. ok is false when no
// table in this tool's data covers that day.
func (p Params) rateOn(c Category, day string) (Paise, string, bool) {
	var found *RateSet
	for i := range p.RateSets {
		if p.RateSets[i].From <= day {
			if found == nil || p.RateSets[i].From > found.From {
				found = &p.RateSets[i]
			}
		}
	}
	if found == nil {
		return 0, "", false
	}
	amount, ok := found.Amounts[c]
	return amount, found.From, ok
}
