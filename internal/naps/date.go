package naps

import (
	"fmt"
	"strings"
	"time"
)

const dayLayout = "2006-01-02"

// ParseDay reads a calendar date written YYYY-MM-DD, the form an <input
// type="date"> sends. Anything else is refused.
func ParseDay(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	t, err := time.Parse(dayLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date written YYYY-MM-DD", raw)
	}
	if t.Year() < 1990 || t.Year() > 2100 {
		return time.Time{}, fmt.Errorf("%q is outside the years this tool works with", raw)
	}
	return t, nil
}

// ParseMonth reads a month written YYYY-MM and returns its first day.
func ParseMonth(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a month written YYYY-MM", raw)
	}
	if t.Year() < 1990 || t.Year() > 2100 {
		return time.Time{}, fmt.Errorf("%q is outside the years this tool works with", raw)
	}
	return t, nil
}

// Day formats a date as YYYY-MM-DD.
func Day(t time.Time) string { return t.Format(dayLayout) }

// MonthKey formats a date's month as YYYY-MM.
func MonthKey(t time.Time) string { return t.Format("2006-01") }

// monthEnd is the last day of the month that starts on first.
func monthEnd(first time.Time) time.Time { return first.AddDate(0, 1, -1) }

// daysIn is the number of calendar days in the month that starts on first.
func daysIn(first time.Time) int { return monthEnd(first).Day() }

// overlap returns the first and last day that [aFrom,aTo] and [bFrom,bTo]
// share, and false when they share none. Every bound is inclusive.
func overlap(aFrom, aTo, bFrom, bTo time.Time) (time.Time, time.Time, bool) {
	from, to := aFrom, aTo
	if bFrom.After(from) {
		from = bFrom
	}
	if bTo.Before(to) {
		to = bTo
	}
	if to.Before(from) {
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

// daysBetween counts the days from a to b inclusive.
func daysBetween(a, b time.Time) int { return int(b.Sub(a).Hours()/24) + 1 }

// TrainingYear is the apprentice's year of training on day: 1 from the start
// date, 2 from the first anniversary of the start, 3 from the second.
func TrainingYear(start, day time.Time) int {
	year := 1
	for !day.Before(start.AddDate(year, 0, 0)) {
		year++
	}
	return year
}
