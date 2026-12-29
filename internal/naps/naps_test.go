package naps

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var (
	now   = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	today = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
)

func day(s string) time.Time { t, _ := ParseDay(s); return t }

func contract(id, name, cat, start, end string) Contract {
	s, e := day(start), day(end).AddDate(0, 0, 1)
	months := (e.Year()-s.Year())*12 + int(e.Month()) - int(s.Month())
	if e.Day() > s.Day() {
		months++
	}
	return Contract{
		ApprenticeID: id, Name: name, ContractNo: "C-" + id, RegisteredOn: start, Trade: "Fitter",
		Category: Category(cat), Start: start, End: end, SanctionedMonths: months, Scheme: "naps",
		FirstTraining: true, DBTReady: true,
	}
}

func mustAdd(t *testing.T, r *Register, c Contract) int {
	t.Helper()
	e, err := r.AddContract(c, now)
	if err != nil {
		t.Fatalf("AddContract: %v", err)
	}
	return e.Seq
}

func fullMonth(root int, month, paid, paidOn string) MonthRecord {
	p, _ := ParseRupees(paid)
	return MonthRecord{Contract: root, Month: month, AttendanceRef: "file A/" + month, Paid: p, PaidOn: paidOn,
		Mode: "bank", PaymentRef: "UTR" + month, ProofRef: "statement " + month}
}

// ---- hazard 4: money typed with commas, rounding ----

func TestParseRupeesCommas(t *testing.T) {
	good := map[string]Paise{
		"8200": 820000, "8,200": 820000, "1,00,000": 10000000, "100,000": 10000000, "10,00,000.50": 100000050,
		"₹ 6,800": 680000, "Rs. 9600.5": 960050, "": 0, "1,234,567": 123456700, "12,34,567": 123456700,
	}
	for in, want := range good {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1,5", "80,50", "1,00,00", "8200,50", "1,0000", "1000,000", ",500", "1,,000", "8.200,50", "-500", "12.345", "abc", "1e3"} {
		if got, err := ParseRupees(bad); err == nil {
			t.Errorf("ParseRupees(%q) = %d, want a refusal", bad, got)
		}
	}
}

func TestEveryWrittenAmountReadsBack(t *testing.T) {
	for _, p := range []Paise{0, 1, 99, 820000, 1378850, 123456789} {
		back, err := ParseRupees(p.Rupees())
		if err != nil || back != p {
			t.Errorf("%d written as %q read back as %d, %v", p, p.Rupees(), back, err)
		}
		back, err = ParseRupees(p.Indian())
		if err != nil || back != p {
			t.Errorf("%d written as %q read back as %d, %v", p, p.Indian(), back, err)
		}
	}
}

func TestAmountsRefuseJSONNumbers(t *testing.T) {
	var p Paise
	if err := json.Unmarshal([]byte(`8200.5`), &p); err == nil {
		t.Fatal("a bare JSON number was accepted")
	}
	if err := json.Unmarshal([]byte(`"8,200.50"`), &p); err != nil || p != 820050 {
		t.Fatalf("got %d, %v", p, err)
	}
}

// ---- hazard 1: the wrong minimum ----

func TestMinimumByCategoryAndYear(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha Rao", "school-10", "2024-11-01", "2027-10-31"))
	b := mustAdd(t, r, contract("B1", "Bala K", "technician", "2023-10-01", "2026-09-30"))
	cases := []struct {
		root  int
		month string
		want  Paise
		years []int
	}{
		{a, "2025-10", 820000, []int{1}},  // year 1, class 10: Rs 8,200
		{a, "2025-11", 902000, []int{2}},  // year 2: 8,200 x 1.10 = 9,020
		{b, "2025-11", 1378850, []int{3}}, // year 3, technician: 10,900 x 1.10 x 1.15 = 13,788.50 exactly
		{b, "2025-10", 1378850, []int{3}},
	}
	for _, c := range cases {
		got, err := r.Assess(c.root, c.month, today)
		if err != nil {
			t.Fatal(err)
		}
		if got.Minimum != c.want || len(got.TrainingYears) != len(c.years) || got.TrainingYears[0] != c.years[0] {
			t.Errorf("%d %s: minimum %s years %v, want %s %v (%s)", c.root, c.month, got.Minimum.Indian(), got.TrainingYears, c.want.Indian(), c.years, got.MinimumError)
		}
	}
}

func TestYearThreeReading(t *testing.T) {
	r := New()
	root := mustAdd(t, r, contract("A1", "Asha", "school-10", "2023-11-01", "2026-10-31"))
	got, _ := r.Assess(root, "2026-01", today)
	if got.Minimum != 1037300 { // 8,200 x 1.10 x 1.15 = 10,373
		t.Fatalf("compounded year 3 = %s", got.Minimum.Indian())
	}
	p := r.Params()
	p.Year3OnYear2 = false
	if _, _, err := r.SetParams(p, "read on the table amount", now); err != nil {
		t.Fatal(err)
	}
	got, _ = r.Assess(root, "2026-01", today)
	if got.Minimum != 1025000 { // 8,200 x 1.25 = 10,250
		t.Fatalf("simple year 3 = %s", got.Minimum.Indian())
	}
}

func TestMonthStraddlingTheAnniversary(t *testing.T) {
	r := New()
	root := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-16", "2027-10-15"))
	got, _ := r.Assess(root, "2026-10", today)
	// 15 days (1-15 Oct) in year 1 at 8,200 and 16 days (16-31 Oct) in year 2 at 9,020, over 31 days:
	// (15 x 820000 + 16 x 902000) / 31 = 26732000 / 31 = 862322.58... rounded up to 862323 paise.
	if got.Minimum != 862323 || len(got.TrainingYears) != 2 {
		t.Fatalf("straddling month = %s years %v", got.Minimum.Indian(), got.TrainingYears)
	}
}

func TestPartMonthAndLeaveRoundUp(t *testing.T) {
	r := New()
	root := mustAdd(t, r, contract("A1", "Asha", "school-5-9", "2025-11-11", "2026-11-10"))
	got, _ := r.Assess(root, "2025-11", today)
	// 20 contract days of 30: 6,800 x 20/30 = 4,533.333... rounded UP to 4,533.34.
	if got.ContractDays != 20 || got.Minimum != 453334 {
		t.Fatalf("part month = %d days, %s", got.ContractDays, got.Minimum.Indian())
	}
	if _, err := r.RecordMonth(MonthRecord{Contract: root, Month: "2025-11", UnauthorisedLeave: 2, AttendanceRef: "x", Paid: 300000, PaidOn: "2025-12-05", Mode: "bank", PaymentRef: "u", ProofRef: "p"}, now, today); err != nil {
		t.Fatal(err)
	}
	got, _ = r.Assess(root, "2025-11", today)
	// 18 payable of 20: 6,800 x 18/30 = 4,080 exactly, and the snapshot taken at recording agrees.
	if got.PayableDays != 18 || got.Minimum != 408000 || got.MinimumAtRecording != 408000 || got.MinimumChanged {
		t.Fatalf("with leave = %d payable, %s", got.PayableDays, got.Minimum.Indian())
	}
}

func TestNoRateIsNeverZero(t *testing.T) {
	r := New()
	root := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-08-01", "2026-07-31"))
	got, _ := r.Assess(root, "2025-09", today) // 1-10 Sep has no table in the tool's data
	if got.MinimumError == "" || got.Complete || !strings.Contains(got.MinimumError, "2025-09-01") {
		t.Fatalf("a day with no table gave minimum %s, error %q, complete %v", got.Minimum.Indian(), got.MinimumError, got.Complete)
	}
	if got.GovStatus != GovUnknown || got.GovShare != 0 {
		t.Fatalf("government share %s %s on a month with no minimum", got.GovStatus, got.GovShare.Indian())
	}
	// The operator adds the earlier table they have checked; the rate change mid-month is then split by day.
	p := r.Params()
	old := map[Category]Paise{}
	for _, c := range Categories {
		old[c.Code] = 600000
	}
	p.RateSets = append(p.RateSets, RateSet{From: "2019-01-01", Amounts: old, Source: "operator"})
	if _, _, err := r.SetParams(p, "earlier table", now); err != nil {
		t.Fatal(err)
	}
	got, _ = r.Assess(root, "2025-09", today)
	// 10 days at 6,000 and 20 days at 8,200 over 30: (6,000,000 + 16,400,000)/30 paise = 746666.67 -> 746667.
	if got.MinimumError != "" || got.Minimum != 746667 || len(got.RateFrom) != 2 {
		t.Fatalf("split month = %s %v %q", got.Minimum.Indian(), got.RateFrom, got.MinimumError)
	}
}

// ---- hazard 2: government share that will not come ----

func TestGovernmentShare(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-12-31"))
	second := contract("B1", "Bala", "school-10", "2025-10-01", "2026-12-31")
	second.FirstTraining = false
	b := mustAdd(t, r, second)
	none := contract("C1", "Chitra", "graduate", "2025-10-01", "2026-12-31")
	none.Scheme = "none"
	c := mustAdd(t, r, none)
	part := mustAdd(t, r, contract("D1", "Dev", "school-5-9", "2026-03-25", "2027-03-24"))

	got, _ := r.Assess(a, "2026-01", today)
	if got.GovStatus != GovExpected || got.GovShare != 150000 || got.EstablishmentDue != 670000 {
		t.Fatalf("full month: %s %s due %s", got.GovStatus, got.GovShare.Indian(), got.EstablishmentDue.Indian())
	}
	got, _ = r.Assess(b, "2026-01", today)
	if got.GovStatus != GovNotEligible || got.EstablishmentDue != 820000 || !strings.Contains(strings.Join(got.GovReasons, " "), "7D(4)") {
		t.Fatalf("second training: %s due %s %v", got.GovStatus, got.EstablishmentDue.Indian(), got.GovReasons)
	}
	got, _ = r.Assess(c, "2026-01", today)
	if got.GovStatus != GovNotEligible || got.EstablishmentDue != 1230000 {
		t.Fatalf("non-NAPS: %s due %s", got.GovStatus, got.EstablishmentDue.Indian())
	}
	got, _ = r.Assess(part, "2026-03", today)
	// 7 days of 31 at 6,800 = 1535.483... -> 1535.49; 25% = 383.87 (rounded down), under the cap.
	if got.Minimum != 153549 || got.GovShare != 38387 {
		t.Fatalf("part month: minimum %s share %s", got.Minimum.Indian(), got.GovShare.Indian())
	}
	// After the last confirmed scheme date the share is not expected.
	got, _ = r.Assess(a, "2026-10", today)
	if got.GovStatus != GovNotConfirmed {
		t.Fatalf("October 2026: %s", got.GovStatus)
	}
}

func TestSharePastSchemeEndIsNotCountedAsExpected(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-12-31"))
	// October 2026 is the second training year: minimum 9,020, establishment share 7,520.
	if _, err := r.RecordMonth(fullMonth(a, "2026-10", "7520", "2026-11-05"), now, today); err != nil {
		t.Fatal(err)
	}
	c, _ := r.Claim("2026-10", today)
	if c.GovExpected != 0 || c.GovUnconfirmed != 150000 {
		t.Fatalf("expected %s unconfirmed %s", c.GovExpected.Indian(), c.GovUnconfirmed.Indian())
	}
	found := false
	for _, ch := range c.Rows[0].Checks {
		if ch.Key == "full" && !ch.OK && strings.Contains(ch.Detail, "₹9,020.00") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no warning that the full stipend may be owed: %+v", c.Rows[0].Checks)
	}
}

// ---- hazard 3: an incomplete month that looks fine ----

func TestNobodyDropsOutOfTheClaim(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	b := mustAdd(t, r, contract("B1", "Bala", "school-10", "2025-10-01", "2026-09-30"))
	if _, err := r.RecordMonth(fullMonth(a, "2026-01", "6700", "2026-02-05"), now, today); err != nil {
		t.Fatal(err)
	}
	c, _ := r.Claim("2026-01", today)
	if len(c.Rows) != 2 || c.Ready != 1 || c.HeldBack != 1 || c.GovExpected != 150000 || c.GovHeld != 150000 {
		t.Fatalf("rows %d ready %d held %d expected %s held %s", len(c.Rows), c.Ready, c.HeldBack, c.GovExpected.Indian(), c.GovHeld.Indian())
	}
	if c.Rows[0].Contract != b || c.Rows[0].Complete {
		t.Fatal("the apprentice with nothing recorded is not first and held back")
	}
	var buf bytes.Buffer
	if err := WritePacket(&buf, c); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "held back,Attendance and payment recorded (nothing is recorded for 2026-01 yet)") || !strings.Contains(out, "DRAFT") || !strings.Contains(out, "not the portal's prescribed format") {
		t.Fatalf("packet:\n%s", out)
	}
	if PacketFilename(c) != "naps-claim-2026-01-DRAFT.csv" {
		t.Fatal(PacketFilename(c))
	}
	tl, _ := r.Timeline(b, today)
	if len(tl) != 12 || tl[3].Status != "missing" {
		t.Fatalf("timeline %+v", tl)
	}
}

func TestEachMissingPieceHoldsBack(t *testing.T) {
	for _, tc := range []struct {
		key  string
		edit func(*MonthRecord)
	}{
		{"attendance", func(m *MonthRecord) { m.AttendanceRef = "" }},
		{"paid", func(m *MonthRecord) { m.Paid = 669999 }},
		{"payment-ref", func(m *MonthRecord) { m.PaymentRef = "" }},
		{"proof", func(m *MonthRecord) { m.ProofRef = "" }},
	} {
		r := New()
		a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
		m := fullMonth(a, "2026-01", "6700", "2026-02-05")
		tc.edit(&m)
		if _, err := r.RecordMonth(m, now, today); err != nil {
			t.Fatal(err)
		}
		got, _ := r.Assess(a, "2026-01", today)
		if got.Complete {
			t.Errorf("%s missing but the month reads complete", tc.key)
		}
	}
	// Late payment, cash, an unregistered contract and an unchecked DBT account.
	r := New()
	c := contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30")
	c.ContractNo, c.DBTReady = "", false
	a := mustAdd(t, r, c)
	m := fullMonth(a, "2026-01", "6700", "2026-02-11")
	m.Mode = "cash"
	if _, err := r.RecordMonth(m, now, today); err != nil {
		t.Fatal(err)
	}
	got, _ := r.Assess(a, "2026-01", today)
	failed := map[string]bool{}
	for _, ch := range got.Checks {
		if !ch.OK {
			failed[ch.Key] = true
		}
	}
	for _, k := range []string{"on-time", "bank", "registered", "dbt"} {
		if !failed[k] {
			t.Errorf("check %s did not fail: %+v", k, got.Checks)
		}
	}
	if got.PayBy != "2026-02-10" {
		t.Errorf("pay by %s", got.PayBy)
	}
}

func TestNothingDueIsSaidPlainly(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	if _, err := r.RecordMonth(MonthRecord{Contract: a, Month: "2026-02", UnauthorisedLeave: 28, AttendanceRef: "sheet"}, now, today); err != nil {
		t.Fatal(err)
	}
	got, _ := r.Assess(a, "2026-02", today)
	if got.Minimum != 0 || got.GovShare != 0 || got.Checks[len(got.Checks)-1].Key != "nothing-due" {
		t.Fatalf("%s %s %+v", got.Minimum.Indian(), got.GovShare.Indian(), got.Checks)
	}
}

func TestMonthValidation(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	bad := []MonthRecord{
		{Contract: a, Month: "2025-09"},                                                // before the contract
		{Contract: a, Month: "2026-01", UnauthorisedLeave: 32},                         // more leave than days
		{Contract: a, Month: "2026-01", Paid: 100, Mode: "bank"},                       // no payment date
		{Contract: a, Month: "2026-01", Paid: 100, PaidOn: "2026-12-30", Mode: "bank"}, // a future date
		{Contract: a, Month: "2026-01", Paid: 100, PaidOn: "2026-02-01", Mode: "upi?"}, // unknown mode
		{Contract: 99, Month: "2026-01"},
	}
	for i, m := range bad {
		if _, err := r.RecordMonth(m, now, today); err == nil {
			t.Errorf("bad month %d was accepted", i)
		}
	}
}

// ---- hazard 5: history rewritten ----

func TestCorrectionsSupersedeAndAreOrderFree(t *testing.T) {
	build := func(lateCorrection bool) ClaimMonth {
		r := New()
		a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
		e, err := r.RecordMonth(fullMonth(a, "2026-01", "5000", "2026-02-05"), now, today)
		if err != nil {
			t.Fatal(err)
		}
		correct := func() {
			if _, err := r.CorrectMonth(e.Seq, fullMonth(a, "2026-01", "6700", "2026-02-05"), "typed the wrong amount", now, today); err != nil {
				t.Fatal(err)
			}
		}
		if !lateCorrection {
			correct()
		}
		if _, err := r.RecordMonth(fullMonth(a, "2026-02", "6700", "2026-03-05"), now, today); err != nil {
			t.Fatal(err)
		}
		if lateCorrection {
			correct()
		}
		c, _ := r.Claim("2026-01", today)
		return c
	}
	inOrder, late := build(false), build(true)
	if inOrder.PaidTotal != 670000 || late.PaidTotal != inOrder.PaidTotal || late.Ready != inOrder.Ready || !late.Rows[0].Corrected {
		t.Fatalf("in order %s ready %d; late %s ready %d", inOrder.PaidTotal.Indian(), inOrder.Ready, late.PaidTotal.Indian(), late.Ready)
	}
}

func TestNoSecondRecordAndNoStaleCorrection(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	e1, _ := r.RecordMonth(fullMonth(a, "2026-01", "5000", "2026-02-05"), now, today)
	if _, err := r.RecordMonth(fullMonth(a, "2026-01", "6700", "2026-02-05"), now, today); err == nil {
		t.Fatal("a second record for the same month was accepted")
	}
	if _, err := r.CorrectMonth(e1.Seq, fullMonth(a, "2026-01", "6700", "2026-02-05"), "", now, today); err == nil {
		t.Fatal("a correction without a reason was accepted")
	}
	e2, err := r.CorrectMonth(e1.Seq, fullMonth(a, "2026-01", "6700", "2026-02-05"), "amount", now, today)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CorrectMonth(e1.Seq, fullMonth(a, "2026-01", "6000", "2026-02-05"), "again", now, today); err == nil {
		t.Fatal("a correction of a superseded entry was accepted")
	}
	if len(r.Log.Entries) != 3 || r.Log.Entries[1].Body == r.Log.Entries[2].Body || e2.Supersedes != e1.Seq {
		t.Fatal("the original entry is not kept beside its correction")
	}
}

func TestTamperIsFoundAtTheRightEntry(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	r.RecordMonth(fullMonth(a, "2026-01", "6700", "2026-02-05"), now, today)
	r.RecordMonth(fullMonth(a, "2026-02", "6700", "2026-03-05"), now, today)
	raw, _ := json.Marshal(r.Log)
	if i, _ := r.Log.Verify(); i != -1 {
		t.Fatalf("a clean chain broke at %d", i)
	}
	mutated := strings.Replace(string(raw), `\"paid\":\"6700.00\"`, `\"paid\":\"8700.00\"`, 1)
	if mutated == string(raw) {
		t.Fatal("test did not mutate anything")
	}
	var l Log
	if err := json.Unmarshal([]byte(mutated), &l); err != nil {
		t.Fatal(err)
	}
	if i, why := l.Verify(); i != 1 || !strings.Contains(why, "entry 2") {
		t.Fatalf("tamper found at %d (%s), want index 1", i, why)
	}
	// Removing an entry breaks the link.
	l2 := Log{Entries: append([]Entry{r.Log.Entries[0]}, r.Log.Entries[2])}
	if i, _ := l2.Verify(); i != 1 {
		t.Fatalf("a removed entry was found at %d", i)
	}
	if r.Log.Entries[0].Version != HashVersion {
		t.Fatal("no version tag")
	}
}

func TestChangedFiguresLapseConfirmationAndNameMonths(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	r.RecordMonth(fullMonth(a, "2026-01", "6700", "2026-02-05"), now, today)
	if ok, _, _ := r.Confirmed(); ok {
		t.Fatal("defaults read as confirmed")
	}
	if _, err := r.Confirm("Priya (accounts)", now); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := r.Confirmed(); !ok {
		t.Fatal("confirmation did not take")
	}
	p := r.Params()
	p.RateSets[0].Amounts["school-10"] = 830000
	_, affected, err := r.SetParams(p, "typo", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(affected) != 1 || !strings.Contains(affected[0], "2026-01") {
		t.Fatalf("affected = %v", affected)
	}
	if ok, _, _ := r.Confirmed(); ok {
		t.Fatal("a changed figure kept its confirmation")
	}
	got, _ := r.Assess(a, "2026-01", today)
	if !got.MinimumChanged || got.MinimumAtRecording != 820000 || got.Minimum != 830000 {
		t.Fatalf("snapshot %s now %s changed %v", got.MinimumAtRecording.Indian(), got.Minimum.Indian(), got.MinimumChanged)
	}
	if err := (Params{}).Validate(); err == nil {
		t.Fatal("empty figures validated")
	}
	p.GovShareBP = 25000
	if _, _, err := r.SetParams(p, "x", now); err == nil {
		t.Fatal("a 250% share was accepted")
	}
}

func TestOneApprenticeTypedTwoWays(t *testing.T) {
	r := New()
	mustAdd(t, r, contract("AP-2025-0001", "Asha Rao", "school-10", "2025-10-01", "2026-09-30"))
	dup := contract("ap 2025 0001", "Asha Rao", "school-10", "2026-01-01", "2026-12-31")
	dup.ContractNo = "OTHER"
	if _, err := r.AddContract(dup, now); err == nil {
		t.Fatal("the same apprentice typed differently got an overlapping second contract")
	}
	same := contract("X9", "A. Rao", "school-10", "2025-10-01", "2026-09-30")
	same.ContractNo = "c-ap-2025-0001"
	if _, err := r.AddContract(same, now); err == nil {
		t.Fatal("a contract number typed differently was entered twice")
	}
	alike := contract("Z1", "asha  rao.", "school-10", "2025-10-01", "2026-09-30")
	mustAdd(t, r, alike)
	c, _ := r.Claim("2026-01", today)
	if len(c.LookAlikes) != 2 {
		t.Fatalf("look-alikes = %v", c.LookAlikes)
	}
}

func TestUnrelatedChangeNamesNoMonths(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	m := fullMonth(a, "2026-01", "6700", "2026-02-05")
	m.UnauthorisedLeave = 2
	r.RecordMonth(m, now, today)
	p := r.Params()
	p.ClaimWindowDays = 45
	_, affected, err := r.SetParams(p, "window", now)
	if err != nil || len(affected) != 0 {
		t.Fatalf("a claim-window change named %v (%v)", affected, err)
	}
}

func TestClaimWindow(t *testing.T) {
	r := New()
	c, _ := r.Claim("2026-11", today)
	if c.WindowSet || c.WindowCloses != "" {
		t.Fatal("a window that was never set reads as set")
	}
	p := r.Params()
	p.ClaimWindowDays = 30
	r.SetParams(p, "portal shows 30 days", now)
	c, _ = r.Claim("2026-11", today)
	if !c.WindowSet || c.WindowCloses != "2026-12-30" || c.WindowDaysOut != 1 {
		t.Fatalf("window %v %s %d", c.WindowSet, c.WindowCloses, c.WindowDaysOut)
	}
}

func TestTrainingYear(t *testing.T) {
	s := day("2025-03-15")
	for d, want := range map[string]int{"2025-03-15": 1, "2026-03-14": 1, "2026-03-15": 2, "2027-03-15": 3, "2028-03-15": 4} {
		if got := TrainingYear(s, day(d)); got != want {
			t.Errorf("%s: year %d, want %d", d, got, want)
		}
	}
}

func TestPreviewUsesTypedLeave(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	got, _ := r.Preview(a, "2026-01", 3, today)
	// 28 payable of 31: 8,200 x 28/31 = 7406.4516... rounded up to 7406.46.
	if got.Minimum != 740646 || got.Recorded || r.Log.Entries[len(r.Log.Entries)-1].Kind != KindContract {
		t.Fatalf("preview %s recorded %v", got.Minimum.Indian(), got.Recorded)
	}
}

// ---- found in review ----

func TestContractDatesCannotRunPastTheSanction(t *testing.T) {
	r := New()
	c := contract("Q9", "Quinn", "graduate", "2026-01-01", "2026-12-31")
	c.End = "2028-12-31" // the end year mistyped: 36 months on a 12-month sanction
	if _, err := r.AddContract(c, now); err == nil || !strings.Contains(err.Error(), "sanctioned 12 months") {
		t.Fatalf("a contract running past its sanction was accepted: %v", err)
	}
	c.Start, c.End = "2025-01-01", "2026-12-31" // the start year mistyped: year-2 rates for a first-year apprentice
	if _, err := r.AddContract(c, now); err == nil {
		t.Fatal("a start date before the sanctioned period was accepted")
	}
	c.Start, c.End = "2026-01-01", "2027-01-01" // a contract written to the anniversary day is still in
	root := mustAdd(t, r, c)
	c.End = "2027-03-31"
	if _, err := r.CorrectContract(root, c, "extended", now); err == nil {
		t.Fatal("a correction running past the sanction was accepted")
	}
	c.SanctionedMonths = 15 // say so, and it is accepted
	if _, err := r.CorrectContract(root, c, "extended", now); err != nil {
		t.Fatal(err)
	}
}

func TestPaymentBeforeTheMonthIsNotOnTime(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	if _, err := r.RecordMonth(fullMonth(a, "2026-05", "6700", "2025-06-05"), now, today); err != nil { // the year mistyped
		t.Fatal(err)
	}
	got, _ := r.Assess(a, "2026-05", today)
	for _, ch := range got.Checks {
		if ch.Key == "on-time" && (ch.OK || !strings.Contains(ch.Detail, "before 2026-05 began")) {
			t.Fatalf("a payment dated before its month reads on time: %+v", ch)
		}
	}
	if _, err := r.RecordMonth(fullMonth(a, "2026-06", "6700", "2026-06-30"), now, today); err != nil { // paid on the month's last day
		t.Fatal(err)
	}
	got, _ = r.Assess(a, "2026-06", today)
	for _, ch := range got.Checks {
		if ch.Key == "on-time" && !ch.OK {
			t.Fatalf("a payment inside the month was flagged: %+v", ch)
		}
	}
}

// The limit the History tab, README and docs now state: entries cut off the
// end of the file leave a chain that still verifies, so only a backup and the
// entry count show the loss.
func TestCutOffTailStillVerifies(t *testing.T) {
	r := New()
	a := mustAdd(t, r, contract("A1", "Asha", "school-10", "2025-10-01", "2026-09-30"))
	r.RecordMonth(fullMonth(a, "2026-01", "6700", "2026-02-05"), now, today)
	cut := Log{Entries: r.Log.Entries[:1]}
	if i, _ := cut.Verify(); i != -1 {
		t.Fatalf("a cut-off tail now breaks at %d: update the wording that says it does not", i)
	}
}
