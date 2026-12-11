package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
PRAGMA foreign_keys = ON;
PRAGMA journal_mode = WAL;
PRAGMA busy_timeout = 5000;
PRAGMA synchronous = NORMAL;

CREATE TABLE IF NOT EXISTS categories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	parent_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS products (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	price_min INTEGER NOT NULL DEFAULT 0,
	price_max INTEGER NOT NULL DEFAULT 0,
	price_display TEXT NOT NULL DEFAULT '',
	image_url TEXT NOT NULL DEFAULT '',
	badge TEXT NOT NULL DEFAULT '',
	available INTEGER NOT NULL DEFAULT 1,
	featured INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS product_variants (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	weight TEXT NOT NULL DEFAULT '',
	price INTEGER NOT NULL CHECK(price >= 0),
	sale_mode TEXT NOT NULL DEFAULT '',
	available INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS product_preparations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	sort_order INTEGER NOT NULL DEFAULT 0,
	active INTEGER NOT NULL DEFAULT 1,
	UNIQUE(product_id, name)
);

CREATE TABLE IF NOT EXISTS carts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	token TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS cart_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	cart_id INTEGER NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
	variant_id INTEGER NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
	preparation TEXT NOT NULL DEFAULT '',
	quantity INTEGER NOT NULL CHECK(quantity > 0),
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(cart_id, variant_id, preparation)
);

CREATE TABLE IF NOT EXISTS orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	public_code TEXT NOT NULL UNIQUE,
	customer_name TEXT NOT NULL,
	phone TEXT NOT NULL,
	fulfillment TEXT NOT NULL CHECK(fulfillment IN ('delivery','pickup')),
	address TEXT NOT NULL DEFAULT '',
	comment TEXT NOT NULL DEFAULT '',
	payment_method TEXT NOT NULL CHECK(payment_method IN ('online','on_delivery')),
	payment_status TEXT NOT NULL DEFAULT 'unpaid',
	status TEXT NOT NULL DEFAULT 'pending_confirmation',
	total INTEGER NOT NULL,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS order_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	product_id INTEGER NOT NULL DEFAULT 0,
	variant_id INTEGER NOT NULL DEFAULT 0,
	product_name TEXT NOT NULL,
	variant_name TEXT NOT NULL DEFAULT '',
	preparation TEXT NOT NULL DEFAULT '',
	quantity INTEGER NOT NULL CHECK(quantity > 0),
	unit_price INTEGER NOT NULL,
	line_total INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS order_status_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	old_status TEXT NOT NULL,
	new_status TEXT NOT NULL,
	changed_by TEXT NOT NULL DEFAULT 'system',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS staff_users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL CHECK(role IN ('admin','manager')),
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS payments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	provider TEXT NOT NULL DEFAULT '',
	provider_payment_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'created',
	amount INTEGER NOT NULL,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_categories_parent ON categories(parent_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_products_category ON products(category_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_products_featured ON products(featured, available);
CREATE INDEX IF NOT EXISTS idx_variants_product ON product_variants(product_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status, created_at);
CREATE INDEX IF NOT EXISTS idx_orders_created ON orders(created_at);
CREATE INDEX IF NOT EXISTS idx_order_items_order ON order_items(order_id);
CREATE INDEX IF NOT EXISTS idx_order_history_order ON order_status_history(order_id, id);
CREATE INDEX IF NOT EXISTS idx_cart_items_cart ON cart_items(cart_id);
`

func openDB(path string) (*sql.DB, error) {
	if err := os.MkdirAll(dirOf(path), 0755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err = db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err = migrateStaffRoles(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate staff roles: %w", err)
	}
	if err = db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// migrateStaffRoles reduces the old three-role schema to admin and manager.
// SQLite cannot alter a CHECK constraint in place, so the small table is rebuilt.
func migrateStaffRoles(db *sql.DB) error {
	var tableSQL string
	err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='staff_users'`).Scan(&tableSQL)
	if err != nil || !strings.Contains(tableSQL, "'operator'") {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DROP TABLE IF EXISTS staff_users_new`); err != nil {
		return err
	}
	if _, err = tx.Exec(`CREATE TABLE staff_users_new (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL UNIQUE,
		display_name TEXT NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL CHECK(role IN ('admin','manager')),
		active INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO staff_users_new(id,username,display_name,password_hash,role,active,created_at)
		SELECT id,username,display_name,password_hash,
			CASE WHEN role='operator' THEN 'manager' ELSE role END,
			active,created_at FROM staff_users`); err != nil {
		return err
	}
	if _, err = tx.Exec(`DROP TABLE staff_users`); err != nil {
		return err
	}
	if _, err = tx.Exec(`ALTER TABLE staff_users_new RENAME TO staff_users`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Println("migration: staff roles reduced to admin and manager")
	return nil
}

func dirOf(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i < 0 {
		return "."
	}
	return path[:i]
}

type seedFile struct {
	Categories []seedCategory `json:"categories"`
	Products   []seedProduct  `json:"products"`
}

type seedCategory struct {
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Parent      *string `json:"parent"`
	Sort        int     `json:"sort"`
	Description string  `json:"description"`
}

type seedProduct struct {
	Category     string        `json:"category"`
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	Badge        string        `json:"badge"`
	ImageURL     string        `json:"image_url"`
	Featured     bool          `json:"featured"`
	SortOrder    int           `json:"sort_order"`
	Variants     []seedVariant `json:"variants"`
	Preparations []string      `json:"preparations"`
}

type seedVariant struct {
	Name     string `json:"name"`
	Weight   string `json:"weight"`
	Price    int64  `json:"price"`
	SaleMode string `json:"sale_mode"`
}

func seedIfNeeded(db *sql.DB, seedPath string) error {
	var seeded string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='seeded'`).Scan(&seeded)
	if seeded == "1" {
		return nil
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		_, _ = db.Exec(`INSERT OR REPLACE INTO settings(key,value) VALUES('seeded','1')`)
		return nil
	}
	seedData, err := os.ReadFile(seedPath)
	if err != nil {
		return fmt.Errorf("read menu seed %q: %w", seedPath, err)
	}
	var catalog seedFile
	if err := json.Unmarshal(seedData, &catalog); err != nil {
		return fmt.Errorf("seed json: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	catIDs := map[string]int64{}
	for _, c := range catalog.Categories {
		var parent any
		if c.Parent != nil {
			id, ok := catIDs[*c.Parent]
			if !ok {
				return fmt.Errorf("seed category parent %q is not defined before %q", *c.Parent, c.Slug)
			}
			parent = id
		}
		res, err := tx.Exec(`INSERT INTO categories(parent_id,name,slug,description,sort_order,active) VALUES(?,?,?,?,?,1)
			ON CONFLICT(slug) DO UPDATE SET name=excluded.name, description=excluded.description, sort_order=excluded.sort_order, parent_id=excluded.parent_id, active=1`,
			parent, c.Name, c.Slug, c.Description, c.Sort)
		if err != nil {
			return fmt.Errorf("seed category %s: %w", c.Slug, err)
		}
		id, _ := res.LastInsertId()
		if id == 0 {
			_ = tx.QueryRow(`SELECT id FROM categories WHERE slug=?`, c.Slug).Scan(&id)
		}
		catIDs[c.Slug] = id
	}

	for _, p := range catalog.Products {
		catID, ok := catIDs[p.Category]
		if !ok {
			return fmt.Errorf("seed product %q has unknown category %q", p.Name, p.Category)
		}
		min, max := variantRange(p.Variants)
		if min <= 0 {
			min = 0
		}
		display := displayPrice(min, max)
		res, err := tx.Exec(`INSERT INTO products(category_id,name,description,price_min,price_max,price_display,image_url,badge,available,featured,sort_order)
			VALUES(?,?,?,?,?,?,?,?,1,?,?)`,
			catID, p.Name, p.Description, min, max, display, p.ImageURL, p.Badge, boolToInt(p.Featured), p.SortOrder)
		if err != nil {
			return fmt.Errorf("seed product %s: %w", p.Name, err)
		}
		pid, _ := res.LastInsertId()
		for i, v := range p.Variants {
			weight := strings.TrimSpace(v.Weight)
			name := strings.TrimSpace(v.Name)
			if name == "" {
				name = "Порция"
			}
			if _, err = tx.Exec(`INSERT INTO product_variants(product_id,name,weight,price,sale_mode,available,sort_order) VALUES(?,?,?,?,?,1,?)`,
				pid, name, weight, v.Price*100, v.SaleMode, i); err != nil {
				return fmt.Errorf("seed variant %s: %w", p.Name, err)
			}
		}
		for i, prep := range p.Preparations {
			prep = strings.TrimSpace(prep)
			if prep == "" {
				continue
			}
			if _, err = tx.Exec(`INSERT OR IGNORE INTO product_preparations(product_id,name,sort_order,active) VALUES(?,?,?,1)`, pid, prep, i); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(`INSERT OR REPLACE INTO settings(key,value) VALUES('seeded','1')`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Printf("seed: imported %d categories and %d products", len(catalog.Categories), len(catalog.Products))
	return nil
}

func variantRange(variants []seedVariant) (min, max int64) {
	for _, v := range variants {
		price := v.Price * 100
		if min == 0 || price < min {
			min = price
		}
		if price > max {
			max = price
		}
	}
	return min, max
}

func defaultSettings() SiteSettings {
	return SiteSettings{
		SiteName:     "Раки в Пене",
		Phone:        "+7 (903) 979-13-60",
		Email:        "info@rakipena.ru",
		Address:      "Тюмень · доставка по городу",
		Hours:        "Ежедневно 10:00 — 23:00",
		DeliveryNote: "Доставка по городу. Стоимость и зону доставки уточнит оператор по телефону.",
		VK:           "https://vk.com/rakipena_tmn",
	}
}

func ensureSettings(db *sql.DB) error {
	def := defaultSettings()
	values := map[string]string{
		"site_name":     def.SiteName,
		"phone":         def.Phone,
		"email":         def.Email,
		"address":       def.Address,
		"hours":         def.Hours,
		"delivery_note": def.DeliveryNote,
		"vk":            def.VK,
	}
	for k, v := range values {
		if _, err := db.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, k, v); err != nil {
			return err
		}
	}
	// Мягкая миграция старого текста, который обещал оформление заказа на сайте.
	if _, err := db.Exec(`UPDATE settings SET value=? WHERE key='delivery_note' AND value=?`,
		def.DeliveryNote,
		"Доставка по городу. Стоимость и зону доставки уточнит оператор после оформления заказа."); err != nil {
		return err
	}
	return nil
}

func loadSettings(ctx context.Context, db *sql.DB) (SiteSettings, error) {
	s := defaultSettings()
	rows, err := db.QueryContext(ctx, `SELECT key,value FROM settings`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) != nil {
			continue
		}
		switch k {
		case "site_name":
			s.SiteName = v
		case "phone":
			s.Phone = v
		case "email":
			s.Email = v
		case "address":
			s.Address = v
		case "hours":
			s.Hours = v
		case "delivery_note":
			s.DeliveryNote = v
		case "vk":
			s.VK = v
		}
	}
	return s, rows.Err()
}

func saveSettings(ctx context.Context, db *sql.DB, in SettingsInput) error {
	pairs := map[string]string{
		"site_name":     strings.TrimSpace(in.SiteName),
		"phone":         strings.TrimSpace(in.Phone),
		"email":         strings.TrimSpace(in.Email),
		"address":       strings.TrimSpace(in.Address),
		"hours":         strings.TrimSpace(in.Hours),
		"delivery_note": strings.TrimSpace(in.DeliveryNote),
		"vk":            strings.TrimSpace(in.VK),
	}
	for k, v := range pairs {
		if _, err := db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}
	return nil
}

func setCartUpdated(ctx context.Context, tx *sql.Tx, cartID int64) {
	_, _ = tx.ExecContext(ctx, `UPDATE carts SET updated_at=? WHERE id=?`, nowString(), cartID)
}
