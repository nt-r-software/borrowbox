package sqlite

import (
	"context"
	"fmt"

	"borrowbox/internal/lending"
)

// Seed fills an empty database with fictional data and reports whether it did.
// It never touches a database that already has items. Dates are relative to
// today so the demo always shows overdue, upcoming and returned loans.
func (s *Store) Seed(ctx context.Context, today lending.Date) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("seed: %w", err)
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM items`).Scan(&count); err != nil {
		return false, fmt.Errorf("seed: %w", err)
	}
	if count > 0 {
		return false, nil
	}

	for _, item := range [][2]string{
		{"Taladro percutor", "Con maletín y juego de brocas"},
		{"Tienda de campaña", "Tres plazas, incluye piquetas"},
		{"Cámara réflex", "Objetivo 18-55 mm y cargador"},
		{"Los detectives salvajes", "Edición de bolsillo"},
		{"Proyector portátil", "Cable HDMI en la funda"},
		{"Bicicleta plegable", "Revisar la presión de las ruedas"},
		{"Máquina de coser", ""},
	} {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO items (name, description) VALUES (?, ?)`, item[0], item[1]); err != nil {
			return false, fmt.Errorf("seed items: %w", err)
		}
	}

	const pending = 1
	for _, l := range []struct {
		item                  string
		borrower              string
		loaned, due, returned int // days from today; pending marks an open loan
	}{
		{"Taladro percutor", "Lucía Ferrer", -20, -4, pending},
		{"Cámara réflex", "Marcos Ibáñez", -6, 0, pending},
		{"Tienda de campaña", "Nora Vidal", -2, 5, pending},
		{"Los detectives salvajes", "Hugo Serrano", -10, 21, pending},
		{"Proyector portátil", "Lucía Ferrer", -30, -22, -23},
		{"Bicicleta plegable", "Irene Costa", -45, -38, -35},
	} {
		var returned any
		if l.returned != pending {
			returned = today.AddDays(l.returned)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loans (item_id, borrower, loaned_on, due_on, returned_on)
			SELECT id, ?, ?, ?, ? FROM items WHERE name = ?`,
			l.borrower, today.AddDays(l.loaned), today.AddDays(l.due), returned, l.item); err != nil {
			return false, fmt.Errorf("seed loans: %w", err)
		}
	}
	return true, tx.Commit()
}
