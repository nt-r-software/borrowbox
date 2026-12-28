package lending

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"
)

// fakeRepo records what the service asks to persist. Methods a test does not
// expect to be called panic through the nil embedded interface.
type fakeRepo struct {
	Repository
	item       Item
	loan       Loan
	status     LoanStatus
	returnedOn Date
	err        error
}

func (f *fakeRepo) CreateItem(_ context.Context, item Item) (Item, error) {
	f.item = item
	return item, f.err
}

func (f *fakeRepo) CreateLoan(_ context.Context, loan Loan) (Loan, error) {
	f.loan = loan
	return loan, f.err
}

func (f *fakeRepo) ListLoans(_ context.Context, status LoanStatus) ([]Loan, error) {
	f.status = status
	return nil, f.err
}

func (f *fakeRepo) ReturnLoan(_ context.Context, id int64, on Date) (Loan, error) {
	f.returnedOn = on
	return Loan{ID: id, ReturnedOn: on}, f.err
}

func newTestService(repo Repository) *Service {
	return NewService(repo, func() time.Time {
		return time.Date(2026, 3, 10, 23, 30, 0, 0, time.FixedZone("local", 2*60*60))
	})
}

func assertFields(t *testing.T, err error, want map[string]string) {
	t.Helper()
	var invalid *ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %v, want a ValidationError", err)
	}
	if !maps.Equal(invalid.Fields, want) {
		t.Errorf("fields = %v, want %v", invalid.Fields, want)
	}
}

func TestCreateItemTrimsText(t *testing.T) {
	repo := &fakeRepo{}
	// 80 two-byte characters: the limit counts characters, not bytes.
	name := strings.Repeat("ñ", MaxNameLength)
	if _, err := newTestService(repo).CreateItem(t.Context(), "  "+name+" ", " x "); err != nil {
		t.Fatal(err)
	}
	if repo.item.Name != name || repo.item.Description != "x" {
		t.Errorf("stored %+v", repo.item)
	}
}

func TestCreateItemValidation(t *testing.T) {
	service := newTestService(&fakeRepo{})
	_, err := service.CreateItem(t.Context(), "   ", strings.Repeat("a", MaxDescriptionLength+1))
	assertFields(t, err, map[string]string{"name": CodeRequired, "description": CodeTooLong})
}

func TestLendItemStartsToday(t *testing.T) {
	repo := &fakeRepo{}
	// Due today is allowed: it is the earliest valid date.
	if _, err := newTestService(repo).LendItem(t.Context(), 7, " Nora ", "2026-03-10"); err != nil {
		t.Fatal(err)
	}
	want := Loan{ItemID: 7, Borrower: "Nora", LoanedOn: "2026-03-10", DueOn: "2026-03-10"}
	if repo.loan != want {
		t.Errorf("stored %+v, want %+v", repo.loan, want)
	}
}

func TestLendItemValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		itemID          int64
		borrower, dueOn string
		want            map[string]string
	}{
		"everything missing": {0, "", "", map[string]string{
			"item_id": CodeRequired, "borrower": CodeRequired, "due_on": CodeRequired}},
		"impossible date":   {1, "Nora", "2026-02-30", map[string]string{"due_on": CodeInvalidDate}},
		"yesterday":         {1, "Nora", "2026-03-09", map[string]string{"due_on": CodeInPast}},
		"borrower too long": {1, strings.Repeat("a", MaxBorrowerLength+1), "2026-03-11", map[string]string{"borrower": CodeTooLong}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newTestService(&fakeRepo{}).LendItem(t.Context(), tc.itemID, tc.borrower, tc.dueOn)
			assertFields(t, err, tc.want)
		})
	}
}

func TestLendItemRepositoryErrors(t *testing.T) {
	_, err := newTestService(&fakeRepo{err: ErrNotFound}).LendItem(t.Context(), 1, "Nora", "2026-03-11")
	assertFields(t, err, map[string]string{"item_id": CodeNotFound})

	_, err = newTestService(&fakeRepo{err: ErrItemOnLoan}).LendItem(t.Context(), 1, "Nora", "2026-03-11")
	if !errors.Is(err, ErrItemOnLoan) {
		t.Errorf("error = %v, want ErrItemOnLoan", err)
	}
}

func TestListLoansStatus(t *testing.T) {
	repo := &fakeRepo{}
	service := newTestService(repo)
	if _, err := service.ListLoans(t.Context(), ""); err != nil || repo.status != StatusAll {
		t.Errorf("empty status: got %q, %v; want all", repo.status, err)
	}
	_, err := service.ListLoans(t.Context(), "lost")
	assertFields(t, err, map[string]string{"status": CodeInvalid})
}

func TestReturnLoanUsesToday(t *testing.T) {
	repo := &fakeRepo{}
	if _, err := newTestService(repo).ReturnLoan(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if repo.returnedOn != "2026-03-10" {
		t.Errorf("returned on %s", repo.returnedOn)
	}
}

func TestOverdue(t *testing.T) {
	loan := Loan{DueOn: "2026-03-10"}
	if loan.Overdue("2026-03-10") {
		t.Error("a loan due today must not be overdue")
	}
	if !loan.Overdue("2026-03-11") {
		t.Error("a pending loan past its due date must be overdue")
	}
	loan.ReturnedOn = "2026-03-12"
	if loan.Overdue("2026-03-13") {
		t.Error("a returned loan must not be overdue")
	}
}
