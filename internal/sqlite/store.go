// Package sqlite implements lending.Repository on top of SQLite.
package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"

	"borrowbox/internal/lending"

	driver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed schema.sql
var schema string

type Store struct {
	db *sql.DB
}

var _ lending.Repository = (*Store)(nil)

// Open opens (creating it if needed) the database file at path and ensures the
// schema exists.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := (&url.URL{
		Scheme: "file",
		Opaque: url.PathEscape(path),
		RawQuery: url.Values{"_pragma": {
			"busy_timeout(5000)", "foreign_keys(1)", "journal_mode(WAL)",
		}}.Encode(),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite allows a single writer. One connection avoids "database is locked"
	// errors and is plenty for an application of this size.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) CreateItem(ctx context.Context, item lending.Item) (lending.Item, error) {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO items (name, description) VALUES (?, ?) RETURNING id`,
		item.Name, item.Description).Scan(&item.ID)
	if err != nil {
		return lending.Item{}, fmt.Errorf("create item: %w", err)
	}
	return item, nil
}

func (s *Store) ListItems(ctx context.Context) ([]lending.Item, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.name, i.description, l.id, l.borrower, l.loaned_on, l.due_on
		FROM items i
		LEFT JOIN loans l ON l.item_id = i.id AND l.returned_on IS NULL
		ORDER BY i.name COLLATE NOCASE, i.id`)
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}
	defer rows.Close()

	items := []lending.Item{}
	for rows.Next() {
		var item lending.Item
		var loanID sql.NullInt64
		var borrower, loanedOn, dueOn sql.NullString
		if err := rows.Scan(&item.ID, &item.Name, &item.Description,
			&loanID, &borrower, &loanedOn, &dueOn); err != nil {
			return nil, fmt.Errorf("list items: %w", err)
		}
		if loanID.Valid {
			item.ActiveLoan = &lending.Loan{
				ID: loanID.Int64, ItemID: item.ID, ItemName: item.Name,
				Borrower: borrower.String,
				LoanedOn: lending.Date(loanedOn.String),
				DueOn:    lending.Date(dueOn.String),
			}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const selectLoans = `
	SELECT l.id, l.item_id, i.name, l.borrower, l.loaned_on, l.due_on,
	       COALESCE(l.returned_on, '')
	FROM loans l JOIN items i ON i.id = l.item_id`

func scanLoan(row interface{ Scan(...any) error }) (lending.Loan, error) {
	var l lending.Loan
	err := row.Scan(&l.ID, &l.ItemID, &l.ItemName, &l.Borrower, &l.LoanedOn, &l.DueOn, &l.ReturnedOn)
	return l, err
}

func (s *Store) getLoan(ctx context.Context, id int64) (lending.Loan, error) {
	loan, err := scanLoan(s.db.QueryRowContext(ctx, selectLoans+` WHERE l.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return lending.Loan{}, lending.ErrNotFound
	}
	if err != nil {
		return lending.Loan{}, fmt.Errorf("get loan: %w", err)
	}
	return loan, nil
}

// CreateLoan relies on the database constraints rather than on a previous read,
// so two simultaneous requests cannot both lend the same item.
func (s *Store) CreateLoan(ctx context.Context, loan lending.Loan) (lending.Loan, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO loans (item_id, borrower, loaned_on, due_on)
		VALUES (?, ?, ?, ?) RETURNING id`,
		loan.ItemID, loan.Borrower, loan.LoanedOn, loan.DueOn).Scan(&id)
	if sqliteErr, ok := errors.AsType[*driver.Error](err); ok {
		switch sqliteErr.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE:
			return lending.Loan{}, lending.ErrItemOnLoan
		case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			return lending.Loan{}, lending.ErrNotFound
		}
	}
	if err != nil {
		return lending.Loan{}, fmt.Errorf("create loan: %w", err)
	}
	return s.getLoan(ctx, id)
}

// ListLoans puts pending loans first, most urgent on top, followed by returned
// loans, most recent on top.
func (s *Store) ListLoans(ctx context.Context, status lending.LoanStatus) ([]lending.Loan, error) {
	query := selectLoans
	switch status {
	case lending.StatusPending:
		query += ` WHERE l.returned_on IS NULL`
	case lending.StatusReturned:
		query += ` WHERE l.returned_on IS NOT NULL`
	}
	query += ` ORDER BY l.returned_on IS NOT NULL, l.returned_on DESC, l.due_on, l.id`

	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list loans: %w", err)
	}
	defer rows.Close()

	loans := []lending.Loan{}
	for rows.Next() {
		loan, err := scanLoan(rows)
		if err != nil {
			return nil, fmt.Errorf("list loans: %w", err)
		}
		loans = append(loans, loan)
	}
	return loans, rows.Err()
}

func (s *Store) ReturnLoan(ctx context.Context, id int64, on lending.Date) (lending.Loan, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE loans SET returned_on = ? WHERE id = ? AND returned_on IS NULL`, on, id)
	if err != nil {
		return lending.Loan{}, fmt.Errorf("return loan: %w", err)
	}
	updated, err := res.RowsAffected()
	if err != nil {
		return lending.Loan{}, fmt.Errorf("return loan: %w", err)
	}
	loan, err := s.getLoan(ctx, id)
	if err != nil {
		return lending.Loan{}, err
	}
	if updated == 0 {
		return lending.Loan{}, lending.ErrAlreadyReturned
	}
	return loan, nil
}
