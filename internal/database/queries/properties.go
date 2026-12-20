package queries

import (
	"database/sql"
	"fmt"
	"strings"

	"rentbill/internal/database"
)

// CreateProperty inserts a new property.
func CreateProperty(db *database.DB, name, address string, defaultRent int64) (*database.Property, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("property name is required")
	}
	if defaultRent < 0 {
		return nil, fmt.Errorf("default rent cannot be negative")
	}

	now := database.Now()
	result, err := db.Exec(`
		INSERT INTO properties (name, address, default_rent, created_at)
		VALUES (?, ?, ?, ?)`,
		name, strings.TrimSpace(address), FloatFromPaise(defaultRent), now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert property: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}

	return GetPropertyByID(db, id)
}

// GetAllProperties returns all properties.
// GetAllProperties returns all properties, with optional limit/offset pagination.
func GetAllProperties(db *database.DB, limit, offset int) ([]*database.Property, error) {
	args := []interface{}{}
	query := `
		SELECT id, name, address, default_rent, created_at
		FROM properties
		ORDER BY name ASC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	if offset > 0 {
		query += ` OFFSET ?`
		args = append(args, offset)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	properties := make([]*database.Property, 0)
	for rows.Next() {
		p, err := scanProperty(rows)
		if err != nil {
			return nil, err
		}
		properties = append(properties, p)
	}
	return properties, rows.Err()
}

// CountProperties returns the total count of properties.
func CountProperties(db *database.DB) (int, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM properties`).Scan(&count)
	return count, err
}

// GetPropertyByID returns a single property by ID.
func GetPropertyByID(db *database.DB, id int64) (*database.Property, error) {
	row := db.QueryRow(`
		SELECT id, name, address, default_rent, created_at
		FROM properties WHERE id = ?`, id)
	return scanPropertyRow(row)
}

// UpdateProperty updates property fields.
func UpdateProperty(db *database.DB, id int64, name, address string, defaultRent int64) (*database.Property, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("property name is required")
	}
	if defaultRent < 0 {
		return nil, fmt.Errorf("default rent cannot be negative")
	}

	res, err := db.Exec(`
		UPDATE properties SET name = ?, address = ?, default_rent = ?
		WHERE id = ?`, name, strings.TrimSpace(address), FloatFromPaise(defaultRent), id,
	)
	if err != nil {
		return nil, fmt.Errorf("update property: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return GetPropertyByID(db, id)
}

// DeleteProperty deletes a property if it has no historical bills or credit notes.
// Tenants and expenses referencing it have property_id SET NULL.
func DeleteProperty(db *database.DB, id int64) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM properties WHERE id = ?`, id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return sql.ErrNoRows
	}

	var billCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM bills WHERE property_id = ?`, id).Scan(&billCount); err != nil {
		return err
	}
	if billCount > 0 {
		return fmt.Errorf("cannot delete property with existing bills")
	}

	var cnCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM credit_notes WHERE property_id = ?`, id).Scan(&cnCount); err != nil {
		return err
	}
	if cnCount > 0 {
		return fmt.Errorf("cannot delete property with existing credit notes")
	}

	if _, err := tx.Exec(`UPDATE tenants SET property_id = NULL WHERE property_id = ?`, id); err != nil {
		return fmt.Errorf("unlink tenants: %w", err)
	}
	if _, err := tx.Exec(`UPDATE expenses SET property_id = NULL WHERE property_id = ?`, id); err != nil {
		return fmt.Errorf("unlink expenses: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM properties WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete property: %w", err)
	}
	return tx.Commit()
}

// GetPropertyTenants returns all active tenants for a property.
func GetPropertyTenants(db *database.DB, propertyID int64) ([]*database.Tenant, error) {
	rows, err := db.Query(`
		SELECT t.id, t.name, t.phone, t.email, t.property_id, COALESCE(p.name, ''),
			t.rent, t.move_in_date, t.security_deposit, t.opening_arrear,
			t.eb_rate, t.eb_last_reading, t.water_mode, t.water_fixed, t.water_rate, t.water_last_reading,
			t.payment_upi, t.payment_bank_name, t.payment_account_no, t.payment_ifsc,
			t.is_active, t.created_at
		FROM tenants t
		LEFT JOIN properties p ON t.property_id = p.id
		WHERE t.property_id = ? AND t.is_active = 1
		ORDER BY t.name ASC`, propertyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tenants := make([]*database.Tenant, 0)
	for rows.Next() {
		t, err := scanTenant(rows)
		if err != nil {
			return nil, err
		}
		tenants = append(tenants, t)
	}
	return tenants, rows.Err()
}

func scanProperty(rows *sql.Rows) (*database.Property, error) {
	var p database.Property
	var address sql.NullString
	var defaultRent float64
	err := rows.Scan(&p.ID, &p.Name, &address, &defaultRent, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.Address = address.String
	p.DefaultRent = PaiseFromFloat(defaultRent)
	return &p, nil
}

func scanPropertyRow(row *sql.Row) (*database.Property, error) {
	var p database.Property
	var address sql.NullString
	var defaultRent float64
	err := row.Scan(&p.ID, &p.Name, &address, &defaultRent, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.Address = address.String
	p.DefaultRent = PaiseFromFloat(defaultRent)
	return &p, nil
}
