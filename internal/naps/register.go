package naps

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Contract is one apprenticeship contract as registered on the portal.
type Contract struct {
	ApprenticeID     string   `json:"apprenticeId"` // the apprentice's registration number on the portal
	Name             string   `json:"name"`
	ContractNo       string   `json:"contractNo"`   // the contract registration number; empty until registered
	RegisteredOn     string   `json:"registeredOn"` // the contract registration date, as the portal shows it
	Trade            string   `json:"trade"`        // the sanctioned trade or course
	TradeCode        string   `json:"tradeCode"`
	Category         Category `json:"category"`
	Start            string   `json:"start"` // training start date in the contract
	End              string   `json:"end"`   // training end date in the contract
	SanctionedMonths int      `json:"sanctionedMonths"`
	Scheme           string   `json:"scheme"`        // "naps", or "none" when the establishment pays the whole stipend
	FirstTraining    bool     `json:"firstTraining"` // the apprentice's first apprenticeship training
	DBTReady         bool     `json:"dbtReady"`      // the operator has checked the apprentice's bank account can receive DBT
	Note             string   `json:"note"`
}

// MonthRecord is one apprentice-month: attendance and the stipend actually paid.
type MonthRecord struct {
	Contract           int    `json:"contract"` // the sequence number of the contract's first entry
	Month              string `json:"month"`    // YYYY-MM
	UnauthorisedLeave  int    `json:"unauthorisedLeave"`
	AttendanceRef      string `json:"attendanceRef"` // where the attendance sheet is kept
	Paid               Paise  `json:"paid"`          // the establishment's payment to the apprentice for this month
	PaidOn             string `json:"paidOn"`
	Mode               string `json:"mode"`       // bank, cheque or cash
	PaymentRef         string `json:"paymentRef"` // UTR or cheque number
	ProofRef           string `json:"proofRef"`   // where the bank statement or payment advice is kept
	MinimumAtRecording Paise  `json:"minimumAtRecording"`
	ParamsAtRecording  string `json:"paramsAtRecording"` // fingerprint of the figures it was recorded under
}

// Confirmation is the operator's statement that they checked every figure.
type Confirmation struct {
	Fingerprint string `json:"fingerprint"`
	By          string `json:"by"`
}

// ContractState is a contract as it stands after every correction.
type ContractState struct {
	Root       int      `json:"root"` // the sequence number of its first entry: the apprentice's key
	CurrentSeq int      `json:"currentSeq"`
	Versions   []int    `json:"versions"`
	Contract   Contract `json:"contract"`
}

// MonthState is an apprentice-month as it stands after every correction.
type MonthState struct {
	Root       int         `json:"root"`
	CurrentSeq int         `json:"currentSeq"`
	Versions   []int       `json:"versions"`
	Record     MonthRecord `json:"record"`
}

type monthKey struct {
	contract int
	month    string
}

// Register is the log and the state replayed from it. The state is never
// stored: it is rebuilt from the entries every time the file is opened.
type Register struct {
	Log           Log
	contracts     map[int]*ContractState
	order         []int
	months        map[monthKey]*MonthState
	monthBySeq    map[int]monthKey
	contractBySeq map[int]int
	params        Params
	paramsSeq     int
	confirmation  *Confirmation
	confirmSeq    int
}

// New is an empty register using the default figures, not yet confirmed.
func New() *Register {
	r := &Register{}
	if err := r.replay(); err != nil {
		panic(err) // an empty log cannot fail to replay
	}
	return r
}

// Load replays a log read from disk. A body that cannot be read is an error:
// a damaged file must never open as a shorter, clean-looking register.
func Load(l Log) (*Register, error) {
	r := &Register{Log: l}
	if err := r.replay(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Register) replay() error {
	r.contracts = map[int]*ContractState{}
	r.order = nil
	r.months = map[monthKey]*MonthState{}
	r.monthBySeq = map[int]monthKey{}
	r.contractBySeq = map[int]int{}
	r.params = DefaultParams()
	r.paramsSeq = 0
	r.confirmation = nil
	r.confirmSeq = 0
	for _, e := range r.Log.Entries {
		if err := r.apply(e); err != nil {
			return fmt.Errorf("entry %d: %w", e.Seq, err)
		}
	}
	return nil
}

func (r *Register) apply(e Entry) error {
	switch e.Kind {
	case KindContract:
		var c Contract
		if err := json.Unmarshal([]byte(e.Body), &c); err != nil {
			return fmt.Errorf("the contract cannot be read: %w", err)
		}
		if e.Supersedes == 0 {
			r.contracts[e.Seq] = &ContractState{Root: e.Seq, CurrentSeq: e.Seq, Versions: []int{e.Seq}, Contract: c}
			r.order = append(r.order, e.Seq)
			r.contractBySeq[e.Seq] = e.Seq
			return nil
		}
		root, ok := r.contractBySeq[e.Supersedes]
		if !ok {
			return fmt.Errorf("it corrects entry %d, which is not a contract", e.Supersedes)
		}
		cs := r.contracts[root]
		cs.CurrentSeq, cs.Contract = e.Seq, c
		cs.Versions = append(cs.Versions, e.Seq)
		r.contractBySeq[e.Seq] = root
	case KindMonth:
		var m MonthRecord
		if err := json.Unmarshal([]byte(e.Body), &m); err != nil {
			return fmt.Errorf("the month cannot be read: %w", err)
		}
		key := monthKey{m.Contract, m.Month}
		if e.Supersedes == 0 {
			r.months[key] = &MonthState{Root: e.Seq, CurrentSeq: e.Seq, Versions: []int{e.Seq}, Record: m}
			r.monthBySeq[e.Seq] = key
			return nil
		}
		oldKey, ok := r.monthBySeq[e.Supersedes]
		if !ok {
			return fmt.Errorf("it corrects entry %d, which is not a month", e.Supersedes)
		}
		ms := r.months[oldKey]
		if oldKey != key {
			// A correction may move a record to the right month or apprentice.
			delete(r.months, oldKey)
			r.months[key] = ms
		}
		ms.CurrentSeq, ms.Record = e.Seq, m
		ms.Versions = append(ms.Versions, e.Seq)
		r.monthBySeq[e.Seq] = key
		for _, v := range ms.Versions {
			r.monthBySeq[v] = key
		}
	case KindParams:
		var p Params
		if err := json.Unmarshal([]byte(e.Body), &p); err != nil {
			return fmt.Errorf("the figures cannot be read: %w", err)
		}
		p.Normalise()
		r.params, r.paramsSeq = p, e.Seq
	case KindConfirm:
		var c Confirmation
		if err := json.Unmarshal([]byte(e.Body), &c); err != nil {
			return fmt.Errorf("the confirmation cannot be read: %w", err)
		}
		r.confirmation, r.confirmSeq = &c, e.Seq
	default:
		return fmt.Errorf("unknown kind %q", e.Kind)
	}
	return nil
}

// Params are the figures now in force, as a deep copy: editing the copy must
// never change a figure without an entry in the log.
func (r *Register) Params() Params { return r.params.clone() }

// Confirmed reports whether the operator has confirmed the figures now in
// force. Any change to a figure after the confirmation lapses it.
func (r *Register) Confirmed() (bool, *Confirmation, int) {
	if r.confirmation == nil {
		return false, nil, 0
	}
	return r.confirmation.Fingerprint == r.params.Fingerprint(), r.confirmation, r.confirmSeq
}

// Contracts in the order they were first entered.
func (r *Register) Contracts() []ContractState {
	out := make([]ContractState, 0, len(r.order))
	for _, root := range r.order {
		out = append(out, *r.contracts[root])
	}
	return out
}

// Contract by its root sequence number.
func (r *Register) Contract(root int) (ContractState, bool) {
	cs, ok := r.contracts[root]
	if !ok {
		return ContractState{}, false
	}
	return *cs, true
}

// Month returns the record for an apprentice-month, if one has been made.
func (r *Register) Month(contract int, month string) (MonthState, bool) {
	ms, ok := r.months[monthKey{contract, month}]
	if !ok {
		return MonthState{}, false
	}
	return *ms, true
}

// Normalise makes the key two spellings of one thing share: case, spaces and
// punctuation removed. "AB-1234 " and "ab1234" are the same apprentice.
func Normalise(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func clean(c *Contract) {
	for _, s := range []*string{&c.ApprenticeID, &c.Name, &c.ContractNo, &c.RegisteredOn, &c.Trade, &c.TradeCode, &c.Start, &c.End, &c.Scheme, &c.Note} {
		*s = strings.TrimSpace(*s)
	}
	c.Scheme = strings.ToLower(c.Scheme)
}

// validateContract checks a contract on its own, and against every other
// contract except the one it corrects (root, 0 for a new one).
func (r *Register) validateContract(c Contract, root int) error {
	if c.ApprenticeID == "" {
		return errors.New("the apprentice's registration number on the portal is needed")
	}
	if c.Name == "" {
		return errors.New("the apprentice's name is needed")
	}
	if c.Trade == "" {
		return errors.New("the sanctioned trade is needed")
	}
	if _, err := ParseCategory(string(c.Category)); err != nil {
		return err
	}
	start, err := ParseDay(c.Start)
	if err != nil {
		return fmt.Errorf("training start: %w", err)
	}
	end, err := ParseDay(c.End)
	if err != nil {
		return fmt.Errorf("training end: %w", err)
	}
	if !end.After(start) {
		return errors.New("the training end date must come after the start date")
	}
	if c.SanctionedMonths < 1 || c.SanctionedMonths > 48 {
		return errors.New("the sanctioned duration must be between 1 and 48 months")
	}
	// A mistyped start or end date must not price, and expect a government share
	// for, months the sanction does not cover.
	if limit := start.AddDate(0, c.SanctionedMonths, 0); end.After(limit) {
		return fmt.Errorf("the training dates %s to %s run past the sanctioned %d months (which end on %s): correct the dates or the sanctioned duration", c.Start, c.End, c.SanctionedMonths, Day(limit.AddDate(0, 0, -1)))
	}
	if c.Scheme != "naps" && c.Scheme != "none" {
		return fmt.Errorf("scheme %q is not \"naps\" or \"none\"", c.Scheme)
	}
	if c.RegisteredOn != "" {
		if _, err := ParseDay(c.RegisteredOn); err != nil {
			return fmt.Errorf("contract registration date: %w", err)
		}
	}
	for _, other := range r.order {
		if other == root {
			continue
		}
		o := r.contracts[other].Contract
		if Normalise(o.ApprenticeID) == Normalise(c.ApprenticeID) {
			oStart, _ := ParseDay(o.Start)
			oEnd, _ := ParseDay(o.End)
			if _, _, clash := overlap(start, end, oStart, oEnd); clash {
				return fmt.Errorf("apprentice %s (%s) already has a contract for overlapping dates (entry %d); correct that one instead", o.ApprenticeID, o.Name, other)
			}
		}
		if c.ContractNo != "" && Normalise(o.ContractNo) == Normalise(c.ContractNo) {
			return fmt.Errorf("contract number %s is already entered for %s (entry %d)", o.ContractNo, o.Name, other)
		}
	}
	return nil
}

// AddContract records a new contract.
func (r *Register) AddContract(c Contract, now time.Time) (Entry, error) {
	clean(&c)
	if err := r.validateContract(c, 0); err != nil {
		return Entry{}, err
	}
	return r.write(KindContract, 0, "", c, now)
}

// CorrectContract records a corrected version of a contract. supersedes must
// be the contract's current entry, so two people cannot correct the same
// version and silently lose one change.
func (r *Register) CorrectContract(supersedes int, c Contract, reason string, now time.Time) (Entry, error) {
	clean(&c)
	root, ok := r.contractBySeq[supersedes]
	if !ok {
		return Entry{}, fmt.Errorf("entry %d is not a contract", supersedes)
	}
	cs := r.contracts[root]
	if cs.CurrentSeq != supersedes {
		return Entry{}, fmt.Errorf("entry %d has already been corrected by entry %d; correct that one", supersedes, cs.CurrentSeq)
	}
	if strings.TrimSpace(reason) == "" {
		return Entry{}, errors.New("say why the contract is being corrected")
	}
	if err := r.validateContract(c, root); err != nil {
		return Entry{}, err
	}
	return r.write(KindContract, supersedes, reason, c, now)
}

func cleanMonth(m *MonthRecord) {
	for _, s := range []*string{&m.Month, &m.AttendanceRef, &m.PaidOn, &m.Mode, &m.PaymentRef, &m.ProofRef} {
		*s = strings.TrimSpace(*s)
	}
	m.Mode = strings.ToLower(m.Mode)
}

// validateMonth checks a month against its contract. today is taken by the
// caller at the moment of entry, so a payment cannot be dated in the future.
func (r *Register) validateMonth(m *MonthRecord, today time.Time) error {
	cs, ok := r.contracts[m.Contract]
	if !ok {
		return fmt.Errorf("entry %d is not an apprentice's contract", m.Contract)
	}
	first, err := ParseMonth(m.Month)
	if err != nil {
		return err
	}
	if first.After(today) {
		return fmt.Errorf("%s has not started yet", m.Month)
	}
	start, _ := ParseDay(cs.Contract.Start)
	end, _ := ParseDay(cs.Contract.End)
	from, to, ok := overlap(start, end, first, monthEnd(first))
	if !ok {
		return fmt.Errorf("%s is outside %s's contract (%s to %s)", m.Month, cs.Contract.Name, cs.Contract.Start, cs.Contract.End)
	}
	days := daysBetween(from, to)
	if m.UnauthorisedLeave < 0 || m.UnauthorisedLeave > days {
		return fmt.Errorf("unauthorised leave must be between 0 and the %d contract days in %s", days, m.Month)
	}
	if m.Paid < 0 {
		return errors.New("the amount paid cannot be negative")
	}
	if m.Paid > 0 {
		if m.PaidOn == "" {
			return errors.New("say on what date the stipend was paid")
		}
		if m.Mode != "bank" && m.Mode != "cheque" && m.Mode != "cash" {
			return fmt.Errorf("payment mode %q is not bank, cheque or cash", m.Mode)
		}
	}
	if m.PaidOn != "" {
		paid, err := ParseDay(m.PaidOn)
		if err != nil {
			return fmt.Errorf("payment date: %w", err)
		}
		if paid.After(today) {
			return fmt.Errorf("the payment date %s is after today (%s)", m.PaidOn, Day(today))
		}
		if m.Paid == 0 {
			return errors.New("a payment date was given but no amount")
		}
	}
	if m.Mode != "" && m.Mode != "bank" && m.Mode != "cheque" && m.Mode != "cash" {
		return fmt.Errorf("payment mode %q is not bank, cheque or cash", m.Mode)
	}
	// Snapshot what the month was recorded under, inside the hash.
	a := r.assess(*cs, first, &MonthState{Record: *m}, today) // with this record's own leave
	m.MinimumAtRecording = a.Minimum
	m.ParamsAtRecording = r.params.Fingerprint()
	return nil
}

// RecordMonth records attendance and payment for an apprentice-month. A
// second record for the same month is refused: it has to be a correction.
func (r *Register) RecordMonth(m MonthRecord, now, today time.Time) (Entry, error) {
	cleanMonth(&m)
	if existing, ok := r.months[monthKey{m.Contract, m.Month}]; ok {
		return Entry{}, fmt.Errorf("%s is already recorded for this apprentice (entry %d); correct that entry instead", m.Month, existing.CurrentSeq)
	}
	if err := r.validateMonth(&m, today); err != nil {
		return Entry{}, err
	}
	return r.write(KindMonth, 0, "", m, now)
}

// CorrectMonth records a corrected apprentice-month that supersedes the
// current entry for it.
func (r *Register) CorrectMonth(supersedes int, m MonthRecord, reason string, now, today time.Time) (Entry, error) {
	cleanMonth(&m)
	key, ok := r.monthBySeq[supersedes]
	if !ok {
		return Entry{}, fmt.Errorf("entry %d is not an apprentice-month", supersedes)
	}
	ms := r.months[key]
	if ms.CurrentSeq != supersedes {
		return Entry{}, fmt.Errorf("entry %d has already been corrected by entry %d; correct that one", supersedes, ms.CurrentSeq)
	}
	if strings.TrimSpace(reason) == "" {
		return Entry{}, errors.New("say why the month is being corrected")
	}
	newKey := monthKey{m.Contract, m.Month}
	if other, clash := r.months[newKey]; clash && other != ms {
		return Entry{}, fmt.Errorf("%s is already recorded for that apprentice (entry %d)", m.Month, other.CurrentSeq)
	}
	if err := r.validateMonth(&m, today); err != nil {
		return Entry{}, err
	}
	return r.write(KindMonth, supersedes, reason, m, now)
}

// SetParams records a change to the figures. It names, before saving, the
// apprentice-months whose minimum it changes, so no correction leaves silent
// leftovers; those months keep their snapshot and are shown as changed.
func (r *Register) SetParams(p Params, reason string, now time.Time) (Entry, []string, error) {
	p.Normalise()
	if err := p.Validate(); err != nil {
		return Entry{}, nil, err
	}
	if strings.TrimSpace(reason) == "" {
		return Entry{}, nil, errors.New("say why the figures are being changed")
	}
	if p.Fingerprint() == r.params.Fingerprint() {
		return Entry{}, nil, errors.New("no figure has changed")
	}
	old := r.params
	r.params = p
	var affected []string
	for _, root := range r.order {
		cs := r.contracts[root]
		for key, ms := range r.months {
			if key.contract != root {
				continue
			}
			first, _ := ParseMonth(key.month)
			a := r.assess(*cs, first, ms, now)
			if a.MinimumError == "" && a.Minimum != ms.Record.MinimumAtRecording {
				affected = append(affected, fmt.Sprintf("%s %s: minimum %s when recorded, %s now", cs.Contract.Name, key.month, ms.Record.MinimumAtRecording.Indian(), a.Minimum.Indian()))
			}
		}
	}
	r.params = old
	sort.Strings(affected)
	e, err := r.write(KindParams, r.paramsSeq, reason, p, now)
	return e, affected, err
}

// Confirm records that the operator checked every figure now in force.
func (r *Register) Confirm(by string, now time.Time) (Entry, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return Entry{}, errors.New("say who checked the figures")
	}
	if ok, _, _ := r.Confirmed(); ok {
		return Entry{}, errors.New("these figures are already confirmed")
	}
	return r.write(KindConfirm, 0, "", Confirmation{Fingerprint: r.params.Fingerprint(), By: by}, now)
}

// write appends and replays, so state is always what the log says.
func (r *Register) write(kind Kind, supersedes int, reason string, body any, now time.Time) (Entry, error) {
	e, err := r.Log.append(kind, supersedes, reason, body, now)
	if err != nil {
		return Entry{}, err
	}
	if err := r.apply(e); err != nil {
		r.Log.Entries = r.Log.Entries[:len(r.Log.Entries)-1]
		_ = r.replay()
		return Entry{}, err
	}
	return e, nil
}

// LookAlikes lists pairs of apprentices whose names match once case, spaces
// and punctuation are removed but who were entered as different people.
func (r *Register) LookAlikes() map[int][]string {
	out := map[int][]string{}
	for i, a := range r.order {
		for _, b := range r.order[i+1:] {
			ca, cb := r.contracts[a].Contract, r.contracts[b].Contract
			if Normalise(ca.Name) != "" && Normalise(ca.Name) == Normalise(cb.Name) {
				out[a] = append(out[a], fmt.Sprintf("%s (%s)", cb.Name, cb.ApprenticeID))
				out[b] = append(out[b], fmt.Sprintf("%s (%s)", ca.Name, ca.ApprenticeID))
			}
		}
	}
	return out
}
