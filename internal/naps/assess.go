package naps

import (
	"fmt"
	"math/big"
	"time"
)

// Government-share status for one apprentice-month.
const (
	GovExpected     = "expected"      // eligible, inside the confirmed scheme period
	GovNotConfirmed = "not-confirmed" // the month runs past the last confirmed scheme date
	GovNotEligible  = "not-eligible"  // not a NAPS contract, or not a first-time training
	GovUnknown      = "unknown"       // no minimum could be worked out
)

// Check is one piece of evidence a claim month needs. A failed Block check
// holds the apprentice back from the packet; a failed Warn check is shown but
// does not.
type Check struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Block  bool   `json:"block"`
	Detail string `json:"detail"`
	Rule   string `json:"rule"` // where the requirement comes from
}

// Assessment is everything the tool works out for one apprentice-month.
type Assessment struct {
	Contract      int      `json:"contract"`
	ApprenticeID  string   `json:"apprenticeId"`
	Name          string   `json:"name"`
	ContractNo    string   `json:"contractNo"`
	Trade         string   `json:"trade"`
	Category      Category `json:"category"`
	Month         string   `json:"month"`
	MonthOver     bool     `json:"monthOver"`
	FirstDay      string   `json:"firstDay"` // first contract day in the month
	LastDay       string   `json:"lastDay"`
	DaysInMonth   int      `json:"daysInMonth"`
	ContractDays  int      `json:"contractDays"`
	Unauthorised  int      `json:"unauthorised"`
	PayableDays   int      `json:"payableDays"`
	TrainingYears []int    `json:"trainingYears"`
	RateFrom      []string `json:"rateFrom"` // which tables were used

	Minimum      Paise  `json:"minimum"` // prescribed minimum stipend due for this month
	MinimumError string `json:"minimumError,omitempty"`
	Working      string `json:"working"` // the arithmetic, in words

	GovShare         Paise    `json:"govShare"`
	GovStatus        string   `json:"govStatus"`
	GovReasons       []string `json:"govReasons"`
	EstablishmentDue Paise    `json:"establishmentDue"` // what the establishment must pay if the share comes
	FullDue          Paise    `json:"fullDue"`          // what it must pay if the share does not

	Recorded   bool   `json:"recorded"`
	RecordSeq  int    `json:"recordSeq"`
	Corrected  bool   `json:"corrected"`
	Paid       Paise  `json:"paid"`
	PaidOn     string `json:"paidOn"`
	PayBy      string `json:"payBy"`
	Mode       string `json:"mode"`
	PaymentRef string `json:"paymentRef"`
	ProofRef   string `json:"proofRef"`
	Attendance string `json:"attendanceRef"`
	Shortfall  Paise  `json:"shortfall"` // establishment share still unpaid

	MinimumAtRecording Paise `json:"minimumAtRecording"`
	MinimumChanged     bool  `json:"minimumChanged"`

	Checks   []Check `json:"checks"`
	Complete bool    `json:"complete"`
}

// Assess works out one apprentice-month from the register.
func (r *Register) Assess(contract int, month string, today time.Time) (Assessment, error) {
	cs, ok := r.contracts[contract]
	if !ok {
		return Assessment{}, fmt.Errorf("entry %d is not an apprentice's contract", contract)
	}
	first, err := ParseMonth(month)
	if err != nil {
		return Assessment{}, err
	}
	var rec *MonthState
	if ms, ok := r.months[monthKey{contract, month}]; ok {
		rec = ms
	}
	return r.assess(*cs, first, rec, today), nil
}

// yearFactor is the year's multiplier as an exact fraction.
func (p Params) yearFactor(year int) *big.Rat {
	one := big.NewRat(1, 1)
	y2 := new(big.Rat).Add(one, big.NewRat(p.Year2BP, 10000))
	switch {
	case year <= 1:
		return one
	case year == 2:
		return y2
	case p.Year3OnYear2:
		return new(big.Rat).Mul(y2, new(big.Rat).Add(one, big.NewRat(p.Year3BP, 10000)))
	default:
		return new(big.Rat).Add(one, big.NewRat(p.Year2BP+p.Year3BP, 10000))
	}
}

func (r *Register) assess(cs ContractState, first time.Time, rec *MonthState, today time.Time) Assessment {
	c := cs.Contract
	p := r.params
	last := monthEnd(first)
	a := Assessment{
		Contract: cs.Root, ApprenticeID: c.ApprenticeID, Name: c.Name, ContractNo: c.ContractNo,
		Trade: c.Trade, Category: c.Category, Month: MonthKey(first),
		MonthOver:   today.After(last),
		DaysInMonth: daysIn(first),
		GovReasons:  []string{},
		Checks:      []Check{},
	}
	start, _ := ParseDay(c.Start)
	end, _ := ParseDay(c.End)
	from, to, inContract := overlap(start, end, first, last)
	if !inContract {
		a.MinimumError = "this month is outside the contract"
		a.GovStatus = GovUnknown
		return a
	}
	a.FirstDay, a.LastDay = Day(from), Day(to)
	a.ContractDays = daysBetween(from, to)
	if rec != nil {
		a.Unauthorised = rec.Record.UnauthorisedLeave
	}
	a.PayableDays = a.ContractDays - a.Unauthorised

	// Sum the monthly rate over every contract day, each day at the rate of its
	// own table and its own training year, then pro-rate by calendar days and
	// by the share of contract days not lost to unauthorised leave.
	sum := new(big.Rat)
	seenYear, seenTable := map[int]bool{}, map[string]bool{}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		amount, table, ok := p.rateOn(c.Category, Day(d))
		if !ok {
			a.MinimumError = fmt.Sprintf("no minimum-stipend table in this tool's data covers %s: add the table in force then under Rates & rules", Day(d))
			break
		}
		year := TrainingYear(start, d)
		if !seenYear[year] {
			seenYear[year] = true
			a.TrainingYears = append(a.TrainingYears, year)
		}
		if !seenTable[table] {
			seenTable[table] = true
			a.RateFrom = append(a.RateFrom, table)
		}
		sum.Add(sum, new(big.Rat).Mul(big.NewRat(int64(amount), 1), p.yearFactor(year)))
	}
	if a.MinimumError == "" {
		due := new(big.Rat).Quo(sum, big.NewRat(int64(a.DaysInMonth), 1))
		due.Mul(due, big.NewRat(int64(a.PayableDays), int64(a.ContractDays)))
		a.Minimum = ceilPaise(due)
		a.Working = fmt.Sprintf("%d of %d calendar days in the contract, %d unauthorised leave, so %d payable; each day at its own table and training year; rounded up to the paisa", a.ContractDays, a.DaysInMonth, a.Unauthorised, a.PayableDays)
	}
	a.FullDue = a.Minimum

	// The government share.
	switch {
	case a.MinimumError != "":
		a.GovStatus = GovUnknown
	case c.Scheme != "naps":
		a.GovStatus = GovNotEligible
		a.GovReasons = append(a.GovReasons, "the contract is not under NAPS: the establishment pays the whole stipend")
	case !c.FirstTraining:
		a.GovStatus = GovNotEligible
		a.GovReasons = append(a.GovReasons, "not the apprentice's first apprenticeship training: rule 7D(4) restricts the central share to first-time training")
	default:
		share := floorPaise(new(big.Rat).Mul(big.NewRat(int64(a.Minimum), 1), big.NewRat(p.GovShareBP, 10000)))
		if share > p.GovShareCap {
			share = p.GovShareCap
		}
		a.GovShare = share
		schemeEnd, _ := ParseDay(p.SchemeEnd)
		if to.After(schemeEnd) {
			a.GovStatus = GovNotConfirmed
			a.GovReasons = append(a.GovReasons, fmt.Sprintf("the month runs past %s, the last date NAPS support is confirmed in this tool: check the apprenticeship portal before counting on it", p.SchemeEnd))
		} else {
			a.GovStatus = GovExpected
		}
	}
	a.EstablishmentDue = a.Minimum
	if a.GovStatus == GovExpected || a.GovStatus == GovNotConfirmed {
		a.EstablishmentDue = a.Minimum - a.GovShare
	}

	payBy := first.AddDate(0, 1, p.PayByDay-1)
	a.PayBy = Day(payBy)

	if rec != nil {
		m := rec.Record
		a.Recorded, a.RecordSeq, a.Corrected = true, rec.CurrentSeq, len(rec.Versions) > 1
		a.Paid, a.PaidOn, a.Mode, a.PaymentRef, a.ProofRef, a.Attendance = m.Paid, m.PaidOn, m.Mode, m.PaymentRef, m.ProofRef, m.AttendanceRef
		a.MinimumAtRecording = m.MinimumAtRecording
		a.MinimumChanged = a.MinimumError == "" && m.MinimumAtRecording != a.Minimum
	}
	if a.EstablishmentDue > a.Paid {
		a.Shortfall = a.EstablishmentDue - a.Paid
	}
	a.Checks = r.checks(c, a, last)
	a.Complete = true
	for _, ch := range a.Checks {
		if ch.Block && !ch.OK {
			a.Complete = false
		}
	}
	return a
}

func (r *Register) checks(c Contract, a Assessment, last time.Time) []Check {
	var out []Check
	add := func(key, label string, ok, block bool, detail, rule string) {
		out = append(out, Check{Key: key, Label: label, OK: ok, Block: block, Detail: detail, Rule: rule})
	}
	const ownRule = "this tool's evidence rule"

	registered := c.ContractNo != "" && c.RegisteredOn != "" && c.RegisteredOn <= Day(last)
	detail := "contract " + c.ContractNo + " registered on " + c.RegisteredOn
	if !registered {
		detail = "no contract registration number and date on or before the month's end"
	}
	add("registered", "Contract registered on the portal", registered, true, detail, "Apprenticeship Rules rule 14(1) as substituted by G.S.R. 610(E)")

	add("rate", "Minimum stipend worked out", a.MinimumError == "", true, a.MinimumError, SourceRates)

	if !a.Recorded {
		add("recorded", "Attendance and payment recorded", false, true, "nothing is recorded for "+a.Month+" yet", ownRule)
		return out
	}
	add("attendance", "Attendance sheet referenced", a.Attendance != "", true, orMissing(a.Attendance, "where the signed attendance for the month is kept"), ownRule)
	if a.MinimumError == "" && a.PayableDays == 0 {
		// Nothing is due, so there is no payment to evidence; say so rather than show a paid-in-full tick.
		add("nothing-due", "No stipend due this month", true, false, fmt.Sprintf("all %d contract days were unauthorised leave, so nothing is due and nothing is claimed", a.ContractDays), "G.S.R. 610(E), Format-1 enclosure item (13)")
		return out
	}

	paidOK := a.MinimumError == "" && a.Paid >= a.EstablishmentDue
	detail = fmt.Sprintf("paid %s against an establishment share of %s", a.Paid.Indian(), a.EstablishmentDue.Indian())
	if a.Shortfall > 0 {
		detail += fmt.Sprintf(": %s short", a.Shortfall.Indian())
	}
	add("paid", "Establishment share paid in full", paidOK, true, detail, SourceRates)
	if a.GovStatus == GovNotConfirmed && a.Paid < a.FullDue {
		add("full", "Covered if NAPS support has lapsed", false, false,
			fmt.Sprintf("if the government share does not come, the establishment owes the full %s; paid %s", a.FullDue.Indian(), a.Paid.Indian()),
			"G.S.R. 610(E), Format-1 stipend note")
	}

	monthStart := a.Month + "-01"
	onTime := a.PaidOn != "" && a.PaidOn >= monthStart && a.PaidOn <= a.PayBy
	detail = "paid on " + a.PaidOn + ", due by " + a.PayBy
	switch {
	case a.PaidOn == "":
		detail = "no payment date; due by " + a.PayBy
	case a.PaidOn < monthStart:
		detail = "paid on " + a.PaidOn + ", before " + a.Month + " began: check the date, and that the payment reference is this month's"
	}
	add("on-time", "Paid by the due day", onTime, false, detail, SourcePayBy)

	add("payment-ref", "Payment reference (UTR or cheque number)", a.PaymentRef != "", true, orMissing(a.PaymentRef, "the bank's reference for the transfer"), ownRule)
	add("bank", "Paid through a bank", a.Mode == "bank" || a.Mode == "cheque", false, bankDetail(a.Mode), ownRule)
	add("proof", "Payment proof referenced", a.ProofRef != "", true, orMissing(a.ProofRef, "where the bank statement or payment advice is kept"), ownRule)

	if a.GovStatus == GovExpected || a.GovStatus == GovNotConfirmed {
		add("dbt", "Apprentice's account checked for DBT", c.DBTReady, true, "the government share is paid by DBT to the apprentice's bank account; mark it once you have checked the account", "G.S.R. 610(E), Format-1 stipend note")
	}
	if a.MinimumChanged {
		add("changed", "Figures unchanged since recording", false, false,
			fmt.Sprintf("the minimum was %s when this month was recorded and is %s now: the figures or the contract changed since", a.MinimumAtRecording.Indian(), a.Minimum.Indian()), ownRule)
	}
	return out
}

func orMissing(s, what string) string {
	if s == "" {
		return "missing: " + what
	}
	return s
}

func bankDetail(mode string) string {
	if mode == "bank" || mode == "cheque" {
		return "paid by " + mode
	}
	return "mode: " + orMissing(mode, "not recorded") + "; the portal matches claims against bank records, so a cash payment is hard to evidence"
}

// Preview is Assess with the unauthorised leave the operator is typing, so the
// form shows the minimum for those days before anything is saved. Only the
// figures change; whether the month is recorded, and its checks, are the
// saved record's.
func (r *Register) Preview(contract int, month string, leave int, today time.Time) (Assessment, error) {
	a, err := r.Assess(contract, month, today)
	if err != nil || a.MinimumError != "" || leave < 0 || leave > a.ContractDays {
		return a, err
	}
	first, _ := ParseMonth(month)
	var rec MonthState
	if ms, ok := r.months[monthKey{contract, a.Month}]; ok {
		rec = *ms
	}
	rec.Record.UnauthorisedLeave = leave
	h := r.assess(*r.contracts[contract], first, &rec, today)
	a.Unauthorised, a.PayableDays, a.Minimum, a.Working = h.Unauthorised, h.PayableDays, h.Minimum, h.Working
	a.GovShare, a.EstablishmentDue, a.FullDue = h.GovShare, h.EstablishmentDue, h.FullDue
	return a, nil
}
