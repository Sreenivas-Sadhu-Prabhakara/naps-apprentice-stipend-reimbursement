package naps

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Kind is what one log entry records.
type Kind string

const (
	KindContract Kind = "contract" // an apprenticeship contract, or a correction of one
	KindMonth    Kind = "month"    // one apprentice-month: attendance and stipend payment, or a correction
	KindParams   Kind = "params"   // the operator changed a statutory or scheme figure
	KindConfirm  Kind = "confirm"  // the operator confirmed the whole set of figures against current rules
)

// HashVersion tags the canonical form. A later version that adds a field must
// keep hashing entries tagged with this one exactly as canonical does now.
const HashVersion = "naps-entry-v1"

// GenesisHash is the previous hash of the first entry.
const GenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// Entry is one line of the log. Once written it is never changed or removed.
// A mistake is corrected by a new entry of the same kind that names, in
// Supersedes, the entry it replaces and says why in Reason.
//
// RecordedAt is the machine clock at the moment of writing and cannot be
// chosen. Dates the operator asserts (a payment date, a contract start) live
// inside Body and are labelled as such.
//
// Body is the JSON of the kind's own record, kept as the exact text that was
// hashed, so a later change to a record's fields cannot alter an old hash.
type Entry struct {
	Seq        int       `json:"seq"`
	Version    string    `json:"version"`
	RecordedAt time.Time `json:"recordedAt"`
	Kind       Kind      `json:"kind"`
	Supersedes int       `json:"supersedes,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Body       string    `json:"body"`
	PrevHash   string    `json:"prevHash"`
	Hash       string    `json:"hash"`
}

// canonical builds the hashed bytes by hand, every value length-prefixed.
func (e Entry) canonical() []byte {
	var b strings.Builder
	field := func(key, value string) {
		b.WriteString(key)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(len(value)))
		b.WriteByte(':')
		b.WriteString(value)
		b.WriteByte('\n')
	}
	b.WriteString(e.Version + "\n")
	field("seq", strconv.Itoa(e.Seq))
	field("recordedAt", e.RecordedAt.UTC().Format(time.RFC3339Nano))
	field("kind", string(e.Kind))
	field("supersedes", strconv.Itoa(e.Supersedes))
	field("reason", e.Reason)
	field("body", e.Body)
	field("prevHash", e.PrevHash)
	return []byte(b.String())
}

// ComputeHash is SHA-256 over the previous hash and every field of the entry.
func (e Entry) ComputeHash() string {
	sum := sha256.Sum256(e.canonical())
	return hex.EncodeToString(sum[:])
}

// Log is the whole history, in the order it was written.
type Log struct {
	Entries []Entry `json:"entries"`
}

// Verify re-walks the chain. It returns -1 when every entry is intact, or the
// index of the first entry whose sequence, version, link or hash is wrong,
// with a sentence saying what is wrong.
func (l *Log) Verify() (int, string) {
	prev := GenesisHash
	for i, e := range l.Entries {
		switch {
		case e.Seq != i+1:
			return i, fmt.Sprintf("entry %d carries sequence number %d", i+1, e.Seq)
		case e.Version != HashVersion:
			return i, fmt.Sprintf("entry %d has a version %q this tool does not know", i+1, e.Version)
		case e.PrevHash != prev:
			return i, fmt.Sprintf("entry %d does not link to the entry before it", i+1)
		case e.ComputeHash() != e.Hash:
			return i, fmt.Sprintf("entry %d has been changed since it was written", i+1)
		}
		prev = e.Hash
	}
	return -1, ""
}

// append seals and adds one entry. Validation is the caller's job.
func (l *Log) append(kind Kind, supersedes int, reason string, body any, now time.Time) (Entry, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return Entry{}, fmt.Errorf("could not encode the entry: %w", err)
	}
	prev := GenesisHash
	if n := len(l.Entries); n > 0 {
		prev = l.Entries[n-1].Hash
	}
	e := Entry{
		Seq:        len(l.Entries) + 1,
		Version:    HashVersion,
		RecordedAt: now.UTC(),
		Kind:       kind,
		Supersedes: supersedes,
		Reason:     strings.TrimSpace(reason),
		Body:       string(raw),
		PrevHash:   prev,
	}
	e.Hash = e.ComputeHash()
	l.Entries = append(l.Entries, e)
	return e, nil
}
