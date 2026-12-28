package lending

import (
	"context"
	"errors"
	"time"
)

// Repository is the persistence the service needs. Implementations must
// guarantee, even under concurrent calls, that an item has at most one pending
// loan.
type Repository interface {
	CreateItem(ctx context.Context, item Item) (Item, error)
	ListItems(ctx context.Context) ([]Item, error)
	// CreateLoan returns ErrNotFound if the item does not exist and
	// ErrItemOnLoan if it already has a pending loan.
	CreateLoan(ctx context.Context, loan Loan) (Loan, error)
	ListLoans(ctx context.Context, status LoanStatus) ([]Loan, error)
	// ReturnLoan returns ErrNotFound or ErrAlreadyReturned when it cannot apply.
	ReturnLoan(ctx context.Context, id int64, on Date) (Loan, error)
}

// Service validates input and applies the lending rules.
type Service struct {
	repo Repository
	now  func() time.Time
}

// NewService takes the clock as a parameter so that tests can fix "today".
func NewService(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// Today is the current day in the server's time zone.
func (s *Service) Today() Date { return DateOf(s.now()) }

func (s *Service) CreateItem(ctx context.Context, name, description string) (Item, error) {
	v := validator{}
	item := Item{
		Name:        v.text("name", name, true, MaxNameLength),
		Description: v.text("description", description, false, MaxDescriptionLength),
	}
	if err := v.err(); err != nil {
		return Item{}, err
	}
	return s.repo.CreateItem(ctx, item)
}

func (s *Service) ListItems(ctx context.Context) ([]Item, error) {
	return s.repo.ListItems(ctx)
}

// LendItem starts a loan today.
func (s *Service) LendItem(ctx context.Context, itemID int64, borrower, dueOn string) (Loan, error) {
	today := s.Today()
	v := validator{}
	if itemID <= 0 {
		v["item_id"] = CodeRequired
	}
	loan := Loan{
		ItemID:   itemID,
		Borrower: v.text("borrower", borrower, true, MaxBorrowerLength),
		LoanedOn: today,
	}
	if dueOn == "" {
		v["due_on"] = CodeRequired
	} else if due, err := ParseDate(dueOn); err != nil {
		v["due_on"] = CodeInvalidDate
	} else if due < today {
		v["due_on"] = CodeInPast
	} else {
		loan.DueOn = due
	}
	if err := v.err(); err != nil {
		return Loan{}, err
	}

	created, err := s.repo.CreateLoan(ctx, loan)
	if errors.Is(err, ErrNotFound) {
		return Loan{}, &ValidationError{Fields: map[string]string{"item_id": CodeNotFound}}
	}
	return created, err
}

// ListLoans lists loans by status; an empty status means all of them.
func (s *Service) ListLoans(ctx context.Context, status LoanStatus) ([]Loan, error) {
	switch status {
	case "":
		status = StatusAll
	case StatusAll, StatusPending, StatusReturned:
	default:
		return nil, &ValidationError{Fields: map[string]string{"status": CodeInvalid}}
	}
	return s.repo.ListLoans(ctx, status)
}

// ReturnLoan closes a pending loan today.
func (s *Service) ReturnLoan(ctx context.Context, id int64) (Loan, error) {
	return s.repo.ReturnLoan(ctx, id, s.Today())
}
