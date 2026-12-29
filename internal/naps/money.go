// Package naps holds the rules this tool applies to an apprentice's month: the
// prescribed minimum stipend for the apprentice's category and training year,
// the government share under the National Apprenticeship Promotion Scheme, the
// establishment's share, and the evidence a claim month needs. It is pure: no
// file, no clock, no network. "Today" is always passed in.
package naps

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Paise is an amount of Indian rupees in paise. Nothing in the tool holds money
// in a binary float.
type Paise int64

// maxPaise bounds anything typed: ₹1 crore, far above any monthly stipend.
const maxPaise Paise = 1_00_00_000_00

// ParseRupees reads an amount as a person types it: "8,200", "8200.50",
// "₹ 1,00,000", "Rs. 9600". A comma is accepted only as a well-formed
// thousands separator, in Indian (1,00,000) or international (100,000)
// grouping; "1,5", "80,50" or "1,00,00" are refused rather than guessed at.
// Empty is zero. Negative amounts are refused.
func ParseRupees(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	for _, prefix := range []string{"₹", "Rs.", "Rs", "INR"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q: an amount cannot be negative", raw)
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if strings.Contains(frac, ",") {
		return 0, fmt.Errorf("%q: a comma after the decimal point is not an amount; type it like 8200.50", raw)
	}
	if strings.Contains(whole, ",") {
		if !wellGrouped(whole) {
			return 0, fmt.Errorf("%q: the commas are not in thousands groups (write 1,00,000 or 100,000, or leave them out); a comma is never read as a decimal point", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if whole == "" {
		whole = "0"
	}
	if hasFrac && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q: use at most two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	for _, c := range whole + frac {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%q is not an amount in rupees", raw)
		}
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("%q is too large for a stipend", raw)
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	p := Paise(w*100 + f)
	if p > maxPaise {
		return 0, fmt.Errorf("%q is too large for a stipend", raw)
	}
	return p, nil
}

// wellGrouped reports whether s (digits and commas, no sign or point) uses
// either Indian grouping (last group of three, groups of two before it) or
// international grouping (groups of three throughout).
func wellGrouped(s string) bool {
	parts := strings.Split(s, ",")
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	last := parts[len(parts)-1]
	if len(last) != 3 {
		return false
	}
	head := parts[:len(parts)-1]
	allLen := func(n int) bool {
		for i, p := range head {
			if i == 0 {
				if len(p) > n {
					return false
				}
				continue
			}
			if len(p) != n {
				return false
			}
		}
		return true
	}
	return allLen(3) || allLen(2)
}

// Rupees renders the amount as a plain decimal, "8200.50": the form the data
// file, the packet and every pre-filled input use, and which ParseRupees reads back.
func (p Paise) Rupees() string {
	sign, v := "", int64(p)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Indian renders the amount with Indian digit grouping, "₹1,23,456.50".
func (p Paise) Indian() string {
	sign, v := "", int64(p)
	if v < 0 {
		sign, v = "-", -v
	}
	digits := strconv.FormatInt(v/100, 10)
	grouped := digits
	if len(digits) > 3 {
		head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		grouped = strings.Join(parts, ",") + "," + tail
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, grouped, v%100)
}

// MarshalJSON writes the amount as a decimal-rupee string.
func (p Paise) MarshalJSON() ([]byte, error) { return json.Marshal(p.Rupees()) }

// UnmarshalJSON accepts a decimal-rupee string. A bare JSON number is refused:
// it would have passed through a float on its way here.
func (p *Paise) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return errors.New("amounts are sent as text in rupees, for example \"8200.50\"")
	}
	v, err := ParseRupees(s)
	if err != nil {
		return err
	}
	*p = v
	return nil
}

// ceilPaise rounds an exact rational number of paise up to a whole paisa. Used
// for a minimum, which must never be understated.
func ceilPaise(r *big.Rat) Paise {
	q, m := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if m.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return Paise(q.Int64())
}

// floorPaise rounds down to a whole paisa. Used for money expected from the
// government, which must never be overstated.
func floorPaise(r *big.Rat) Paise {
	q := new(big.Int).Quo(r.Num(), r.Denom())
	return Paise(q.Int64())
}
