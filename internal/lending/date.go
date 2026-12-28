package lending

import (
	"errors"
	"time"
)

// Date is a calendar day in YYYY-MM-DD form. Loans are due on a day, not at an
// instant, so no time or zone is attached. The format sorts chronologically,
// which lets both Go and SQLite compare dates as plain strings.
type Date string

var errInvalidDate = errors.New("date must be a valid YYYY-MM-DD day")

// ParseDate accepts only real calendar days: 2026-02-30 is rejected.
func ParseDate(s string) (Date, error) {
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return "", errInvalidDate
	}
	return Date(s), nil
}

// DateOf returns the calendar day of t in t's own location.
func DateOf(t time.Time) Date { return Date(t.Format(time.DateOnly)) }

// AddDays returns the date n days later (or earlier, if n is negative).
func (d Date) AddDays(n int) Date { return DateOf(d.midnight().AddDate(0, 0, n)) }

// DaysUntil returns the number of days from d to other; negative if other is earlier.
func (d Date) DaysUntil(other Date) int {
	return int(other.midnight().Sub(d.midnight()).Hours() / 24)
}

// midnight uses UTC so that every day lasts exactly 24 hours.
func (d Date) midnight() time.Time {
	t, _ := time.Parse(time.DateOnly, string(d))
	return t
}
