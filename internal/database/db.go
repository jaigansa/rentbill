package database

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps sql.DB for RentBill domain operations.
type DB struct {
	*sql.DB
}

// InitDB opens a SQLite connection, applies pragmas, runs schema migrations,
// and returns a *DB ready for use.
func InitDB(dataSourceName string) (*DB, error) {
	// Ensure the DSN uses the sqlite driver with proper pragmas.
	dsn := dataSourceName
	if dsn == "" {
		return nil, fmt.Errorf("empty data source name")
	}

	rawDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite: %w", err)
	}

	// Pure Go: single connection for SQLite (no concurrent write conflicts).
	rawDB.SetMaxOpenConns(1)
	rawDB.SetMaxIdleConns(1)
	rawDB.SetConnMaxLifetime(0)

	// Apply WAL, busy_timeout, foreign_keys.
	if err := applyPragmas(rawDB); err != nil {
		rawDB.Close()
		return nil, fmt.Errorf("failed to apply pragmas: %w", err)
	}

	db := &DB{rawDB}

	if err := createTables(db); err != nil {
		rawDB.Close()
		return nil, fmt.Errorf("failed to create tables: %w", err)
	}

	if dsn != ":memory:" && !strings.Contains(dsn, "mode=memory") && !strings.HasPrefix(dsn, "file:") {
		_ = os.Chmod(dsn, 0o600)
	}

	log.Printf("database initialized: %s", dsn)
	return db, nil
}

// applyPragmas sets WAL journal mode, busy timeout, and foreign keys.
func applyPragmas(db *sql.DB) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return fmt.Errorf("pragma %s: %w", p, err)
		}
	}
	return nil
}

// migration is a single versioned schema step. Each migration runs inside a
// transaction and is recorded in schema_migrations so it is never applied twice.
// When ignoreErrors is true, individual statement failures are skipped (used for
// ALTER TABLE ADD COLUMN on schemas where the column may already exist).
type migration struct {
	version      int
	name         string
	stmts        []string
	ignoreErrors bool
}

// schemaMigrations is the canonical, ordered list of schema migrations.
// New schema changes must be added here with an incremented version number.
var schemaMigrations = []migration{
	{
		version: 1,
		name:    "create_tables",
		stmts: []string{
			// Properties
			`CREATE TABLE IF NOT EXISTS properties (
				id           INTEGER PRIMARY KEY AUTOINCREMENT,
				name         TEXT NOT NULL,
				address      TEXT,
				default_rent REAL NOT NULL DEFAULT 0,
				created_at   TEXT NOT NULL DEFAULT (datetime('now'))
			)`,
			// Tenants
			`CREATE TABLE IF NOT EXISTS tenants (
				id                 INTEGER PRIMARY KEY AUTOINCREMENT,
				name               TEXT NOT NULL,
				phone              TEXT,
				email              TEXT,
				property_id        INTEGER,
				rent               REAL,
				maintenance_charge REAL NOT NULL DEFAULT 0,
				move_in_date       TEXT,
				move_out_date      TEXT DEFAULT '',
				security_deposit   REAL DEFAULT 0,
				opening_arrear     REAL DEFAULT 0,
				eb_rate            REAL NOT NULL DEFAULT 0,
				eb_last_reading    REAL NOT NULL DEFAULT 0,
				water_mode         TEXT NOT NULL DEFAULT 'fixed',
				water_fixed        REAL NOT NULL DEFAULT 0,
				water_rate         REAL NOT NULL DEFAULT 0,
				water_last_reading REAL NOT NULL DEFAULT 0,
				payment_upi            TEXT DEFAULT '',
				payment_account_holder TEXT DEFAULT '',
				payment_bank_name      TEXT DEFAULT '',
				payment_account_no     TEXT DEFAULT '',
				payment_ifsc           TEXT DEFAULT '',
				is_active          INTEGER NOT NULL DEFAULT 1,
				created_at         TEXT NOT NULL DEFAULT (datetime('now')),
				FOREIGN KEY (property_id) REFERENCES properties(id) ON DELETE SET NULL
			)`,
			// Bills
			`CREATE TABLE IF NOT EXISTS bills (
				id                 INTEGER PRIMARY KEY AUTOINCREMENT,
				bill_number        TEXT UNIQUE NOT NULL,
				tenant_id          INTEGER NOT NULL,
				property_id        INTEGER NOT NULL,
				billing_month      TEXT NOT NULL,
				bill_type          TEXT NOT NULL DEFAULT 'MONTHLY',
				vacate_date        TEXT DEFAULT '',
				issue_date         TEXT NOT NULL,
				due_date           TEXT NOT NULL,
				rent               REAL NOT NULL DEFAULT 0,
				maintenance_charge REAL NOT NULL DEFAULT 0,
				eb_prev_reading    REAL NOT NULL DEFAULT 0,
				eb_curr_reading    REAL NOT NULL DEFAULT 0,
				eb_units           REAL NOT NULL DEFAULT 0,
				eb_rate            REAL NOT NULL DEFAULT 0,
				eb_amount          REAL NOT NULL DEFAULT 0,
				water_mode         TEXT NOT NULL DEFAULT 'fixed',
				water_prev_reading REAL NOT NULL DEFAULT 0,
				water_curr_reading REAL NOT NULL DEFAULT 0,
				water_units        REAL NOT NULL DEFAULT 0,
				water_rate         REAL NOT NULL DEFAULT 0,
				water_amount       REAL NOT NULL DEFAULT 0,
				extra_charge       REAL NOT NULL DEFAULT 0,
				extra_charge_note  TEXT DEFAULT '',
				previous_balance   REAL NOT NULL DEFAULT 0,
				discount_amount    REAL NOT NULL DEFAULT 0,
				deposit_adjusted   REAL NOT NULL DEFAULT 0,
				deposit_refund     REAL NOT NULL DEFAULT 0,
				total_amount       REAL NOT NULL DEFAULT 0,
				paid_amount        REAL NOT NULL DEFAULT 0,
				status             TEXT NOT NULL DEFAULT 'DRAFT',
				notes              TEXT,
				carried_to_bill_id INTEGER,
				created_at         TEXT NOT NULL DEFAULT (datetime('now')),
				updated_at         TEXT NOT NULL DEFAULT (datetime('now')),
				deleted_at         TEXT,
				FOREIGN KEY (tenant_id) REFERENCES tenants(id),
				FOREIGN KEY (property_id) REFERENCES properties(id)
			)`,
			// Payments
			`CREATE TABLE IF NOT EXISTS payments (
				id             INTEGER PRIMARY KEY AUTOINCREMENT,
				bill_id        INTEGER NOT NULL,
				amount         REAL NOT NULL DEFAULT 0,
				payment_date   TEXT NOT NULL,
				payment_method TEXT NOT NULL DEFAULT 'Cash',
				reference_no   TEXT,
				notes          TEXT,
				created_at     TEXT NOT NULL DEFAULT (datetime('now')),
				deleted_at     TEXT,
				FOREIGN KEY (bill_id) REFERENCES bills(id)
			)`,
			// Expenses
			`CREATE TABLE IF NOT EXISTS expenses (
				id             INTEGER PRIMARY KEY AUTOINCREMENT,
				property_id    INTEGER,
				title          TEXT NOT NULL,
				category       TEXT NOT NULL,
				amount         REAL NOT NULL DEFAULT 0,
				expense_date   TEXT NOT NULL,
				paid_to        TEXT,
				payment_method TEXT,
				notes          TEXT,
				created_at     TEXT NOT NULL DEFAULT (datetime('now')),
				deleted_at     TEXT,
				FOREIGN KEY (property_id) REFERENCES properties(id) ON DELETE SET NULL
			)`,
			// Credit notes
			`CREATE TABLE IF NOT EXISTS credit_notes (
				id             INTEGER PRIMARY KEY AUTOINCREMENT,
				credit_number  TEXT UNIQUE NOT NULL,
				tenant_id      INTEGER NOT NULL,
				property_id    INTEGER NOT NULL,
				bill_id        INTEGER,
				amount         REAL NOT NULL DEFAULT 0,
				reason         TEXT,
				issue_date     TEXT NOT NULL,
				status         TEXT NOT NULL DEFAULT 'ACTIVE',
				created_at     TEXT NOT NULL DEFAULT (datetime('now')),
				deleted_at     TEXT,
				FOREIGN KEY (tenant_id) REFERENCES tenants(id),
				FOREIGN KEY (property_id) REFERENCES properties(id),
				FOREIGN KEY (bill_id) REFERENCES bills(id)
			)`,
			// App settings
			`CREATE TABLE IF NOT EXISTS app_settings (
				key   TEXT PRIMARY KEY,
				value TEXT
			)`,
			// App sessions
			`CREATE TABLE IF NOT EXISTS app_sessions (
				token       TEXT PRIMARY KEY,
				created_at  TEXT NOT NULL DEFAULT (datetime('now')),
				last_active TEXT NOT NULL DEFAULT (datetime('now'))
			)`,
		},
	},
	{
		version:      2,
		name:         "backfill_legacy_columns",
		ignoreErrors: true,
		// ALTER TABLE ADD COLUMN for schemas created before columns were folded
		// into CREATE TABLE. Errors are ignored: SQLite has no ADD COLUMN IF NOT EXISTS.
		stmts: []string{
			`ALTER TABLE tenants ADD COLUMN rent REAL`,
			`ALTER TABLE tenants ADD COLUMN maintenance_charge REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN move_in_date TEXT`,
			`ALTER TABLE tenants ADD COLUMN security_deposit REAL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN opening_arrear REAL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN eb_rate REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN eb_last_reading REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN water_mode TEXT NOT NULL DEFAULT 'fixed'`,
			`ALTER TABLE tenants ADD COLUMN water_fixed REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN water_rate REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN water_last_reading REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE tenants ADD COLUMN payment_upi TEXT DEFAULT ''`,
			`ALTER TABLE tenants ADD COLUMN payment_bank_name TEXT DEFAULT ''`,
			`ALTER TABLE tenants ADD COLUMN payment_account_no TEXT DEFAULT ''`,
			`ALTER TABLE tenants ADD COLUMN payment_ifsc TEXT DEFAULT ''`,
			`ALTER TABLE tenants ADD COLUMN is_active INTEGER NOT NULL DEFAULT 1`,
			`ALTER TABLE bills ADD COLUMN issue_date TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE bills ADD COLUMN rent REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN maintenance_charge REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN eb_prev_reading REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN eb_curr_reading REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN eb_units REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN eb_rate REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN eb_amount REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN water_mode TEXT NOT NULL DEFAULT 'fixed'`,
			`ALTER TABLE bills ADD COLUMN water_prev_reading REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN water_curr_reading REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN water_units REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN water_rate REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN water_amount REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN extra_charge REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN extra_charge_note TEXT DEFAULT ''`,
			`ALTER TABLE bills ADD COLUMN previous_balance REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN discount_amount REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN total_amount REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN paid_amount REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN status TEXT NOT NULL DEFAULT 'DRAFT'`,
			`ALTER TABLE bills ADD COLUMN updated_at TEXT`,
			`ALTER TABLE bills ADD COLUMN deleted_at TEXT`,
			`ALTER TABLE bills ADD COLUMN carried_to_bill_id INTEGER`,
			`ALTER TABLE payments ADD COLUMN deleted_at TEXT`,
			`ALTER TABLE expenses ADD COLUMN deleted_at TEXT`,
			`ALTER TABLE expenses ADD COLUMN property_id INTEGER REFERENCES properties(id) ON DELETE SET NULL`,
			`ALTER TABLE credit_notes ADD COLUMN deleted_at TEXT`,
		},
	},
	{
		version: 3,
		name:    "create_indexes",
		stmts: []string{
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_bills_tenant_month
				ON bills(tenant_id, billing_month) WHERE deleted_at IS NULL`,
			`CREATE INDEX IF NOT EXISTS idx_bills_month_status
				ON bills(billing_month, status)`,
			`CREATE INDEX IF NOT EXISTS idx_bills_tenant_status
				ON bills(tenant_id, status, deleted_at)`,
			`CREATE INDEX IF NOT EXISTS idx_bills_carried
				ON bills(carried_to_bill_id)`,
			`CREATE INDEX IF NOT EXISTS idx_payments_bill_date
				ON payments(bill_id, payment_date)`,
			`CREATE INDEX IF NOT EXISTS idx_expenses_date
				ON expenses(expense_date)`,
			`CREATE INDEX IF NOT EXISTS idx_expenses_property
				ON expenses(property_id, deleted_at)`,
			`CREATE INDEX IF NOT EXISTS idx_credit_notes_tenant
				ON credit_notes(tenant_id, deleted_at)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_credit_notes_number
				ON credit_notes(credit_number) WHERE deleted_at IS NULL`,
		},
	},
	{
		version: 4,
		name:    "seed_default_settings",
		stmts: []string{
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('due_date_day', '5')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('printer_enabled', 'false')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('printer_host', '')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('printer_port', '9100')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('printer_paper_width', '58')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('landlord_name', '')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('landlord_phone', '')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('landlord_upi', '')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('default_eb_rate', '0')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('default_water_mode', 'fixed')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('default_water_fixed', '0')`,
			`INSERT OR IGNORE INTO app_settings(key, value) VALUES('default_water_rate', '0')`,
		},
	},
	{
		version:      5,
		name:         "add_vacate_billing_columns",
		ignoreErrors: true,
		stmts: []string{
			`ALTER TABLE tenants ADD COLUMN move_out_date TEXT DEFAULT ''`,
			`ALTER TABLE bills ADD COLUMN bill_type TEXT NOT NULL DEFAULT 'MONTHLY'`,
			`ALTER TABLE bills ADD COLUMN vacate_date TEXT DEFAULT ''`,
			`ALTER TABLE bills ADD COLUMN deposit_adjusted REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE bills ADD COLUMN deposit_refund REAL NOT NULL DEFAULT 0`,
			`DROP INDEX IF EXISTS idx_bills_tenant_month`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_bills_tenant_month ON bills(tenant_id, billing_month, bill_type) WHERE deleted_at IS NULL`,
		},
	},
	{
		version:      6,
		name:         "add_tenant_payment_account_holder",
		ignoreErrors: true,
		stmts: []string{
			`ALTER TABLE tenants ADD COLUMN payment_account_holder TEXT DEFAULT ''`,
		},
	},
}

// createTables builds the schema using versioned migrations and runs legacy
// data migrations for existing databases.
func createTables(db *DB) error {
	// Create the schema_migrations tracking table.
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	// Get the current schema version.
	var currentVersion int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&currentVersion); err != nil {
		return fmt.Errorf("get schema version: %w", err)
	}

	// Run pending migrations inside a transaction.
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer tx.Rollback()

	for _, m := range schemaMigrations {
		if m.version <= currentVersion {
			continue
		}
		for _, stmt := range m.stmts {
			if _, err := tx.Exec(stmt); err != nil && !m.ignoreErrors {
				return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, name) VALUES(?, ?)`, m.version, m.name); err != nil {
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration tx: %w", err)
	}

	if err := migrateLegacyData(db); err != nil {
		return fmt.Errorf("migrate legacy data: %w", err)
	}

	return nil
}

// seedDefaultSetting inserts a default setting only if it does not already exist.
func seedDefaultSetting(db *DB, key, value string) error {
	_, err := db.Exec(
		`INSERT OR IGNORE INTO app_settings(key, value) VALUES(?, ?)`,
		key, value,
	)
	return err
}

// DisablePIN removes the PIN and revokes all sessions (for -reset-pin).
func DisablePIN(db *DB) error {
	_, err := db.Exec(`DELETE FROM app_settings WHERE key IN ('app_pin', 'app_pin_hash', 'app_pin_enabled')`)
	if err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM app_sessions`)
	return err
}

func hasColumn(db *DB, table, column string) bool {
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			if name == column {
				return true
			}
		}
	}
	return false
}

// migrateLegacyData backfills columns from older RentBill schemas without losing data.
// Legacy schemas stored monetary amounts in rupees; the new schema stores paise,
// so all money values are multiplied by 100 during migration.
func migrateLegacyData(db *DB) error {
	// 1. Backfill bills.rent from legacy base_rent (rupees stored as REAL -> PaiseFromFloat converts to paise on read).
	if hasColumn(db, "bills", "base_rent") {
		if _, err := db.Exec(`UPDATE bills SET rent = base_rent WHERE (rent IS NULL OR rent = 0) AND base_rent > 0`); err != nil {
			return err
		}
	}
	// 2. Backfill bills.issue_date from created_at.
	if _, err := db.Exec(`UPDATE bills SET issue_date = substr(created_at, 1, 10) WHERE (issue_date IS NULL OR issue_date = '') AND created_at IS NOT NULL`); err != nil {
		return err
	}
	// 3. Backfill bills EB columns from legacy electricity_* columns.
	if hasColumn(db, "bills", "electricity_amount") {
		if _, err := db.Exec(`
			UPDATE bills
			SET eb_prev_reading = COALESCE(prev_electricity_meter, 0),
				eb_curr_reading = COALESCE(curr_electricity_meter, 0),
				eb_rate = COALESCE(electricity_rate, 0),
				eb_units = COALESCE(electricity_units, 0),
				eb_amount = COALESCE(electricity_amount, 0)
			WHERE eb_amount = 0 AND eb_curr_reading = 0 AND (electricity_amount > 0 OR curr_electricity_meter > 0)`); err != nil {
			return err
		}
	}
	// 4. Backfill bills water_mode & readings from legacy water_billing_type / prev_water_meter / curr_water_meter.
	if hasColumn(db, "bills", "water_billing_type") {
		if _, err := db.Exec(`
			UPDATE bills
			SET water_mode = CASE WHEN UPPER(COALESCE(water_billing_type, '')) = 'METER' THEN 'unit' ELSE 'fixed' END,
				water_prev_reading = COALESCE(prev_water_meter, 0),
				water_curr_reading = COALESCE(curr_water_meter, 0),
				water_rate = COALESCE(water_rate, 0),
				water_amount = COALESCE(water_amount, 0)
			WHERE water_prev_reading = 0 AND water_curr_reading = 0
				AND (UPPER(COALESCE(water_billing_type, '')) = 'METER' OR prev_water_meter > 0 OR curr_water_meter > 0)`); err != nil {
			return err
		}
	}
	// 5. Backfill tenant utility defaults from legacy properties & tenant columns.
	if hasColumn(db, "properties", "electricity_rate") {
		if _, err := db.Exec(`
			UPDATE tenants
			SET eb_rate = COALESCE((SELECT p.electricity_rate FROM properties p WHERE p.id = tenants.property_id), 0)
			WHERE eb_rate = 0 AND property_id IS NOT NULL`); err != nil {
			return err
		}
	}
	if hasColumn(db, "properties", "water_charge") {
		if _, err := db.Exec(`
			UPDATE tenants
			SET water_fixed = COALESCE((SELECT p.water_charge FROM properties p WHERE p.id = tenants.property_id), 0),
				water_rate = COALESCE((SELECT p.water_rate FROM properties p WHERE p.id = tenants.property_id), 0),
				water_mode = CASE
					WHEN UPPER(COALESCE((SELECT p.water_billing_type FROM properties p WHERE p.id = tenants.property_id), '')) = 'METER' THEN 'unit'
					ELSE COALESCE(NULLIF(water_mode, ''), 'fixed')
				END
			WHERE water_fixed = 0 AND water_rate = 0 AND property_id IS NOT NULL`); err != nil {
			return err
		}
	}
	if hasColumn(db, "properties", "maintenance_charge") {
		if _, err := db.Exec(`
			UPDATE tenants
			SET maintenance_charge = COALESCE((SELECT p.maintenance_charge FROM properties p WHERE p.id = tenants.property_id), 0)
			WHERE maintenance_charge = 0 AND property_id IS NOT NULL`); err != nil {
			return err
		}
	}
	if hasColumn(db, "tenants", "initial_elec_meter") {
		if _, err := db.Exec(`
			UPDATE tenants
			SET eb_last_reading = COALESCE(
				(SELECT b.eb_curr_reading FROM bills b WHERE b.tenant_id = tenants.id AND b.deleted_at IS NULL ORDER BY b.billing_month DESC, b.id DESC LIMIT 1),
				COALESCE(initial_elec_meter, 0)
			)
			WHERE eb_last_reading = 0`); err != nil {
			return err
		}
	}
	if hasColumn(db, "tenants", "initial_water_meter") {
		if _, err := db.Exec(`
			UPDATE tenants
			SET water_last_reading = COALESCE(
				(SELECT b.water_curr_reading FROM bills b WHERE b.tenant_id = tenants.id AND b.deleted_at IS NULL ORDER BY b.billing_month DESC, b.id DESC LIMIT 1),
				COALESCE(initial_water_meter, 0)
			)
			WHERE water_last_reading = 0`); err != nil {
			return err
		}
	}
	// 6. If legacy expenses.property_id is NOT NULL, relax it so general (NULL) expenses work.
	if err := relaxExpensesPropertyNotNull(db); err != nil {
		return err
	}
	// 7. Link any un-carried prior unpaid bills when a newer bill for the same tenant has previous_balance > 0.
	if _, err := db.Exec(`
		UPDATE bills
		SET carried_to_bill_id = (
			SELECT b2.id FROM bills b2
			WHERE b2.tenant_id = bills.tenant_id
				AND b2.deleted_at IS NULL
				AND b2.billing_month > bills.billing_month
				AND b2.previous_balance > 0
			ORDER BY b2.billing_month ASC, b2.id ASC
			LIMIT 1
		)
		WHERE deleted_at IS NULL
			AND carried_to_bill_id IS NULL
			AND total_amount > paid_amount
			AND EXISTS (
				SELECT 1 FROM bills b2
				WHERE b2.tenant_id = bills.tenant_id
					AND b2.deleted_at IS NULL
					AND b2.billing_month > bills.billing_month
					AND b2.previous_balance > 0
			)`); err != nil {
		return err
	}
	return nil
}

func relaxExpensesPropertyNotNull(db *DB) error {
	rows, err := db.Query(`PRAGMA table_info(expenses)`)
	if err != nil {
		return nil
	}
	var propNotNull bool
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			if name == "property_id" && notnull == 1 {
				propNotNull = true
			}
		}
	}
	rows.Close()
	if !propNotNull {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmts := []string{
		`CREATE TABLE expenses_new (
			id             INTEGER PRIMARY KEY AUTOINCREMENT,
			property_id    INTEGER,
			title          TEXT NOT NULL,
			category       TEXT NOT NULL,
			amount         REAL NOT NULL DEFAULT 0,
			expense_date   TEXT NOT NULL,
			paid_to        TEXT,
			payment_method TEXT,
			notes          TEXT,
			created_at     TEXT NOT NULL DEFAULT (datetime('now')),
			deleted_at     TEXT,
			FOREIGN KEY (property_id) REFERENCES properties(id) ON DELETE SET NULL
		)`,
		`INSERT INTO expenses_new (id, property_id, title, category, amount, expense_date, paid_to, payment_method, notes, created_at, deleted_at)
		 SELECT id, property_id, title, category, amount, expense_date, paid_to, payment_method, notes, created_at, deleted_at FROM expenses`,
		`DROP TABLE expenses`,
		`ALTER TABLE expenses_new RENAME TO expenses`,
		`CREATE INDEX IF NOT EXISTS idx_expenses_date ON expenses(expense_date)`,
		`CREATE INDEX IF NOT EXISTS idx_expenses_property ON expenses(property_id, deleted_at)`,
	}
	for _, s := range stmts {
		if _, err := tx.Exec(s); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Now returns current time in RFC3339 for consistent timestamps.
func Now() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// DefaultDBPath returns the default per-user SQLite database file path.
func DefaultDBPath() string {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "rentbill", "rentbill.db")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "share", "rentbill", "rentbill.db")
	}
	return filepath.Join("data", "rentbill.db")
}

// ResolveConfigDBPathFile returns the file path storing the user-configured DB path.
func ResolveConfigDBPathFile() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "rentbill", "db_path")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "rentbill", "db_path")
	}
	return filepath.Join("data", "db_path")
}

// ReadSavedDBPath reads a persisted custom DB path if configured.
func ReadSavedDBPath() string {
	b, err := os.ReadFile(ResolveConfigDBPathFile())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveDBPath persists a custom DB path to the config file.
func SaveDBPath(dbPath string) error {
	cfgFile := ResolveConfigDBPathFile()
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0o700); err != nil {
		return err
	}
	return os.WriteFile(cfgFile, []byte(strings.TrimSpace(dbPath)+"\n"), 0o600)
}

// ClearSavedDBPath removes the saved custom DB path override.
func ClearSavedDBPath() error {
	err := os.Remove(ResolveConfigDBPathFile())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// CopyDatabaseTo checkpoints WAL and writes a clean atomic copy of db to destPath.
func CopyDatabaseTo(db *DB, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}
	_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	if _, err := db.Exec(`VACUUM INTO ?`, destPath); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	_ = os.Chmod(destPath, 0o600)
	return nil
}
