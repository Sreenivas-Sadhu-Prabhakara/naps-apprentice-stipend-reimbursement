package naps

import (
	"fmt"
	"sort"
	"time"
)

// ClaimMonth is the picture of one month across every apprentice whose
// contract covers any day of it. Nobody is left out: an apprentice with no
// record at all appears, held back, with the reason.
type ClaimMonth struct {
	Month       string       `json:"month"`
	MonthOver   bool         `json:"monthOver"`
	Rows        []Assessment `json:"rows"`
	Ready       int          `json:"ready"`
	HeldBack    int          `json:"heldBack"`
	Draft       bool         `json:"draft"` // the figures are not confirmed by the operator
	Fingerprint string       `json:"fingerprint"`

	MinimumTotal Paise `json:"minimumTotal"`
	PaidTotal    Paise `json:"paidTotal"`
	// GovExpected: shares on complete rows inside the confirmed scheme period.
	// GovHeld: shares on rows held back for missing evidence.
	// GovUnconfirmed: shares for months past the confirmed scheme end.
	GovExpected    Paise `json:"govExpected"`
	GovHeld        Paise `json:"govHeld"`
	GovUnconfirmed Paise `json:"govUnconfirmed"`
	ShortfallTotal Paise `json:"shortfallTotal"`

	WindowSet     bool   `json:"windowSet"`
	WindowCloses  string `json:"windowCloses"`
	WindowDaysOut int    `json:"windowDaysOut"` // days until it closes; negative once closed

	LookAlikes map[int][]string `json:"lookAlikes"`
}

// Claim builds the month's picture. today is the machine's date at the moment
// of asking.
func (r *Register) Claim(month string, today time.Time) (ClaimMonth, error) {
	first, err := ParseMonth(month)
	if err != nil {
		return ClaimMonth{}, err
	}
	last := monthEnd(first)
	confirmed, _, _ := r.Confirmed()
	out := ClaimMonth{
		Month: MonthKey(first), MonthOver: today.After(last), Rows: []Assessment{},
		Draft: !confirmed, Fingerprint: r.params.Fingerprint(), LookAlikes: map[int][]string{},
	}
	for _, root := range r.order {
		cs := r.contracts[root]
		start, _ := ParseDay(cs.Contract.Start)
		end, _ := ParseDay(cs.Contract.End)
		if _, _, ok := overlap(start, end, first, last); !ok {
			continue
		}
		var rec *MonthState
		if ms, ok := r.months[monthKey{root, out.Month}]; ok {
			rec = ms
		}
		a := r.assess(*cs, first, rec, today)
		out.Rows = append(out.Rows, a)
		out.MinimumTotal += a.Minimum
		out.PaidTotal += a.Paid
		out.ShortfallTotal += a.Shortfall
		if a.Complete {
			out.Ready++
		} else {
			out.HeldBack++
		}
		switch {
		case a.GovStatus == GovNotConfirmed:
			out.GovUnconfirmed += a.GovShare
		case a.GovStatus == GovExpected && a.Complete:
			out.GovExpected += a.GovShare
		case a.GovStatus == GovExpected:
			out.GovHeld += a.GovShare
		}
	}
	// Held back first, so the list to act on is at the top.
	sort.SliceStable(out.Rows, func(i, j int) bool {
		if out.Rows[i].Complete != out.Rows[j].Complete {
			return !out.Rows[i].Complete
		}
		return out.Rows[i].Name < out.Rows[j].Name
	})
	if days := r.params.ClaimWindowDays; days > 0 {
		closes := last.AddDate(0, 0, days)
		out.WindowSet = true
		out.WindowCloses = Day(closes)
		out.WindowDaysOut = int(closes.Sub(today).Hours() / 24)
	}
	alike := r.LookAlikes()
	for _, row := range out.Rows {
		if names, ok := alike[row.Contract]; ok {
			out.LookAlikes[row.Contract] = names
		}
	}
	return out, nil
}

// MonthStatus is one cell of an apprentice's timeline.
type MonthStatus struct {
	Month    string `json:"month"`
	Status   string `json:"status"` // complete, incomplete, missing, in-progress
	Problems int    `json:"problems"`
}

// Timeline is every month of a contract up to the current month, so a gap
// three months back is as visible as one this month.
func (r *Register) Timeline(root int, today time.Time) ([]MonthStatus, error) {
	cs, ok := r.contracts[root]
	if !ok {
		return nil, fmt.Errorf("entry %d is not an apprentice's contract", root)
	}
	start, _ := ParseDay(cs.Contract.Start)
	end, _ := ParseDay(cs.Contract.End)
	out := []MonthStatus{}
	for first := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !first.After(end) && !first.After(today); first = first.AddDate(0, 1, 0) {
		var rec *MonthState
		if ms, ok := r.months[monthKey{root, MonthKey(first)}]; ok {
			rec = ms
		}
		a := r.assess(*cs, first, rec, today)
		s := MonthStatus{Month: a.Month}
		for _, ch := range a.Checks {
			if ch.Block && !ch.OK {
				s.Problems++
			}
		}
		switch {
		case !a.MonthOver && !a.Recorded:
			s.Status = "in-progress"
		case !a.Recorded:
			s.Status = "missing"
		case a.Complete:
			s.Status = "complete"
		default:
			s.Status = "incomplete"
		}
		out = append(out, s)
	}
	return out, nil
}
