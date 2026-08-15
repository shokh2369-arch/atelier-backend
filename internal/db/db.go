package db

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

type Options struct {
	TursoURL       string
	TursoAuthToken string
	DatabasePath   string
}

// Open connects to Turso when TURSO_DATABASE_URL is set, otherwise local SQLite.
func Open(opt Options) (*sql.DB, string, error) {
	if opt.TursoURL != "" {
		db, err := openTurso(opt.TursoURL, opt.TursoAuthToken)
		if err != nil {
			return nil, "", err
		}
		label := maskURL(opt.TursoURL)
		if err := prepare(db); err != nil {
			_ = db.Close()
			return nil, "", err
		}
		return db, "turso:" + label, nil
	}

	db, err := openSQLite(opt.DatabasePath)
	if err != nil {
		return nil, "", err
	}
	if err := prepare(db); err != nil {
		_ = db.Close()
		return nil, "", err
	}
	return db, "sqlite:" + opt.DatabasePath, nil
}

func openTurso(rawURL, token string) (*sql.DB, error) {
	dsn := strings.TrimSpace(rawURL)
	if token != "" && !strings.Contains(dsn, "authToken=") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn = dsn + sep + "authToken=" + url.QueryEscape(token)
	}

	db, err := sql.Open("libsql", dsn)
	if err != nil {
		return nil, fmt.Errorf("turso open: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("turso ping: %w", err)
	}
	return db, nil
}

func openSQLite(path string) (*sql.DB, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", filepath.ToSlash(path))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func prepare(db *sql.DB) error {
	if err := migrate(db); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := seed(db); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return nil
}

func maskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "configured"
	}
	return u.Host
}

func migrate(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS users (
  id TEXT PRIMARY KEY,
  telegram_id TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  username TEXT,
  phone TEXT,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
)`,
		`CREATE TABLE IF NOT EXISTS products (
  id TEXT PRIMARY KEY,
  name_uz_latn TEXT NOT NULL,
  name_uz_cyrl TEXT NOT NULL,
  name_ru TEXT NOT NULL,
  desc_uz_latn TEXT NOT NULL,
  desc_uz_cyrl TEXT NOT NULL,
  desc_ru TEXT NOT NULL,
  price INTEGER NOT NULL,
  discount_percent INTEGER NOT NULL DEFAULT 0,
  audience TEXT NOT NULL,
  category TEXT NOT NULL,
  image TEXT NOT NULL,
  images_json TEXT NOT NULL DEFAULT '[]',
  sizes_json TEXT NOT NULL DEFAULT '[]',
  colors_json TEXT NOT NULL DEFAULT '[]',
  in_stock INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at TEXT NOT NULL DEFAULT (datetime('now'))
)`,
		`CREATE TABLE IF NOT EXISTS wishlist (
  user_id TEXT NOT NULL,
  product_id TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  PRIMARY KEY (user_id, product_id),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
)`,
		`CREATE TABLE IF NOT EXISTS orders (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  full_name TEXT NOT NULL,
  phone TEXT NOT NULL,
  viloyat_id TEXT NOT NULL,
  zone_id TEXT NOT NULL,
  city TEXT NOT NULL,
  street TEXT NOT NULL,
  landmark TEXT,
  subtotal_uzs INTEGER NOT NULL,
  delivery_fee_uzs INTEGER NOT NULL,
  total_uzs INTEGER NOT NULL,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  FOREIGN KEY (user_id) REFERENCES users(id)
)`,
		`CREATE TABLE IF NOT EXISTS order_items (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  order_id TEXT NOT NULL,
  product_id TEXT NOT NULL,
  name TEXT NOT NULL,
  size TEXT NOT NULL,
  quantity INTEGER NOT NULL,
  unit_price INTEGER NOT NULL,
  image TEXT NOT NULL,
  FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE
)`,
		`CREATE TABLE IF NOT EXISTS delivery_zones (
  id TEXT PRIMARY KEY,
  viloyat_id TEXT NOT NULL,
  name_uz_latn TEXT NOT NULL,
  name_uz_cyrl TEXT NOT NULL,
  name_ru TEXT NOT NULL,
  fee_uzs INTEGER NOT NULL,
  eta_days TEXT NOT NULL
)`,
		`CREATE TABLE IF NOT EXISTS login_sessions (
  nonce TEXT PRIMARY KEY,
  token TEXT,
  user_json TEXT,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  completed_at TEXT
)`,
		`CREATE INDEX IF NOT EXISTS idx_products_audience ON products(audience)`,
		`CREATE INDEX IF NOT EXISTS idx_products_category ON products(category)`,
		`CREATE INDEX IF NOT EXISTS idx_orders_user ON orders(user_id)`,
	}

	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("exec %q: %w", truncate(stmt, 48), err)
		}
	}
	// Additive migrations for existing databases.
	if err := ensureColumn(db, "orders", "updated_at", "TEXT"); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status)`); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_orders_created ON orders(created_at)`); err != nil {
		return err
	}
	return nil
}

// ensureColumn adds a column when it is missing (SQLite has no IF NOT EXISTS for columns).
func ensureColumn(db *sql.DB, table, column, ddl string) error {
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid       int
			name, typ string
			notnull   int
			dflt      sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, ddl))
	return err
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
