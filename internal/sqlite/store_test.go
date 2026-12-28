package sqlite

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"borrowbox/internal/lending"
)

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func newStore(t *testing.T) *Store {
	return openTestStore(t, filepath.Join(t.TempDir(), "test.db"))
}

func addItem(t *testing.T, s *Store, name string) lending.Item {
	t.Helper()
	item, err := s.CreateItem(t.Context(), lending.Item{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func lend(t *testing.T, s *Store, itemID int64, due lending.Date) lending.Loan {
	t.Helper()
	loan, err := s.CreateLoan(t.Context(), lending.Loan{
		ItemID: itemID, Borrower: "Nora", LoanedOn: "2026-03-01", DueOn: due})
	if err != nil {
		t.Fatal(err)
	}
	return loan
}

func TestLoanLifecycle(t *testing.T) {
	s := newStore(t)
	drill := addItem(t, s, "Drill")
	loan := lend(t, s, drill.ID, "2026-03-10")
	if loan.ItemName != "Drill" || !loan.Pending() {
		t.Errorf("created loan = %+v", loan)
	}

	items, err := s.ListItems(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ActiveLoan == nil || *items[0].ActiveLoan != loan {
		t.Errorf("items = %+v, want the pending loan attached", items)
	}

	if _, err := s.CreateLoan(t.Context(), lending.Loan{ItemID: drill.ID, Borrower: "Hugo",
		LoanedOn: "2026-03-01", DueOn: "2026-03-02"}); !errors.Is(err, lending.ErrItemOnLoan) {
		t.Errorf("second loan error = %v, want ErrItemOnLoan", err)
	}

	returned, err := s.ReturnLoan(t.Context(), loan.ID, "2026-03-05")
	if err != nil || returned.ReturnedOn != "2026-03-05" {
		t.Errorf("ReturnLoan = %+v, %v", returned, err)
	}
	if _, err := s.ReturnLoan(t.Context(), loan.ID, "2026-03-06"); !errors.Is(err, lending.ErrAlreadyReturned) {
		t.Errorf("second return error = %v, want ErrAlreadyReturned", err)
	}

	items, err = s.ListItems(t.Context())
	if err != nil || len(items) != 1 || items[0].ActiveLoan != nil {
		t.Errorf("after return items = %+v, %v; want one available item", items, err)
	}
	lend(t, s, drill.ID, "2026-04-01") // available again
}

func TestMissingRows(t *testing.T) {
	s := newStore(t)
	if _, err := s.CreateLoan(t.Context(), lending.Loan{ItemID: 99, Borrower: "Nora",
		LoanedOn: "2026-03-01", DueOn: "2026-03-02"}); !errors.Is(err, lending.ErrNotFound) {
		t.Errorf("CreateLoan error = %v, want ErrNotFound", err)
	}
	if _, err := s.ReturnLoan(t.Context(), 99, "2026-03-01"); !errors.Is(err, lending.ErrNotFound) {
		t.Errorf("ReturnLoan error = %v, want ErrNotFound", err)
	}
}

func TestListLoansFiltersAndSorts(t *testing.T) {
	s := newStore(t)
	for _, l := range []struct{ item, due, returned lending.Date }{
		{"later", "2026-03-20", ""},
		{"old return", "2026-03-05", "2026-03-02"},
		{"sooner", "2026-03-10", ""},
		{"new return", "2026-03-04", "2026-03-08"},
	} {
		loan := lend(t, s, addItem(t, s, string(l.item)).ID, l.due)
		if l.returned != "" {
			if _, err := s.ReturnLoan(t.Context(), loan.ID, l.returned); err != nil {
				t.Fatal(err)
			}
		}
	}
	for status, want := range map[lending.LoanStatus][]string{
		lending.StatusPending:  {"sooner", "later"},
		lending.StatusReturned: {"new return", "old return"},
		lending.StatusAll:      {"sooner", "later", "new return", "old return"},
	} {
		loans, err := s.ListLoans(t.Context(), status)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, l := range loans {
			got = append(got, l.ItemName)
		}
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", status, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s = %v, want %v", status, got, want)
				break
			}
		}
	}
}

func TestConcurrentLoansOnlyOneWins(t *testing.T) {
	// Two stores on one file behave like two separate processes.
	path := filepath.Join(t.TempDir(), "shared.db")
	stores := []*Store{openTestStore(t, path), openTestStore(t, path)}
	item := addItem(t, stores[0], "Drill")

	errs := make([]error, 20)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = stores[i%2].CreateLoan(t.Context(), lending.Loan{ItemID: item.ID,
				Borrower: "Nora", LoanedOn: "2026-03-01", DueOn: "2026-03-02"})
		})
	}
	wg.Wait()

	wins := 0
	for _, err := range errs {
		if err == nil {
			wins++
		} else if !errors.Is(err, lending.ErrItemOnLoan) {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if wins != 1 {
		t.Errorf("%d loans succeeded, want 1", wins)
	}
}

func TestSeed(t *testing.T) {
	// The odd file name checks that paths are escaped, and reopening it checks
	// that data survives a restart.
	path := filepath.Join(t.TempDir(), "my data?#1.db")
	const today = lending.Date("2026-03-10")
	first := openTestStore(t, path)
	if seeded, err := first.Seed(t.Context(), today); err != nil || !seeded {
		t.Fatalf("first Seed = %v, %v", seeded, err)
	}
	first.Close()

	s := openTestStore(t, path)
	if seeded, err := s.Seed(t.Context(), today); err != nil || seeded {
		t.Fatalf("second Seed = %v, %v; want it skipped", seeded, err)
	}
	pending, err := s.ListLoans(t.Context(), lending.StatusPending)
	if err != nil {
		t.Fatal(err)
	}
	returned, err := s.ListLoans(t.Context(), lending.StatusReturned)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 4 || len(returned) != 2 {
		t.Fatalf("got %d pending and %d returned loans, want 4 and 2", len(pending), len(returned))
	}
	if !pending[0].Overdue(today) {
		t.Error("sample data should include an overdue loan")
	}
}
