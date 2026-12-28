// Package lending holds the business rules of BorrowBox. It knows nothing about
// HTTP or SQL.
package lending

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	MaxNameLength        = 80
	MaxDescriptionLength = 280
	MaxBorrowerLength    = 80
)

// Item is an object that can be lent. ActiveLoan is nil when it is available.
type Item struct {
	ID          int64
	Name        string
	Description string
	ActiveLoan  *Loan
}

// Loan records that an item was handed to someone. ReturnedOn is empty while
// the loan is pending.
type Loan struct {
	ID         int64
	ItemID     int64
	ItemName   string
	Borrower   string
	LoanedOn   Date
	DueOn      Date
	ReturnedOn Date
}

func (l Loan) Pending() bool { return l.ReturnedOn == "" }

// Overdue reports whether a pending loan is past its due date. A loan due today
// is not overdue yet.
func (l Loan) Overdue(today Date) bool { return l.Pending() && l.DueOn < today }

// LoanStatus filters loan listings.
type LoanStatus string

const (
	StatusPending  LoanStatus = "pending"
	StatusReturned LoanStatus = "returned"
	StatusAll      LoanStatus = "all"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrItemOnLoan      = errors.New("item is already on loan")
	ErrAlreadyReturned = errors.New("loan was already returned")
)

// Codes reported per field in a ValidationError.
const (
	CodeRequired    = "required"
	CodeTooLong     = "too_long"
	CodeInvalidDate = "invalid_date"
	CodeInPast      = "in_past"
	CodeNotFound    = "not_found"
	CodeInvalid     = "invalid"
)

// ValidationError maps each rejected field to a stable, translatable code.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation failed" }

type validator map[string]string

func (v validator) text(field, value string, required bool, max int) string {
	value = strings.TrimSpace(value)
	switch {
	case required && value == "":
		v[field] = CodeRequired
	case utf8.RuneCountInString(value) > max:
		v[field] = CodeTooLong
	}
	return value
}

func (v validator) err() error {
	if len(v) == 0 {
		return nil
	}
	return &ValidationError{Fields: v}
}
