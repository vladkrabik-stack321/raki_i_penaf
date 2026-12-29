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
	sort_order INTEGER NOT NULL DEFAULT 0,
	kbju_kcal REAL,
	kbju_protein REAL,
	kbju_fat REAL,
	kbju_carbs REAL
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
	source TEXT NOT NULL DEFAULT 'admin',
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
	if err = migrateOrderSource(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate order source: %w", err)
	}
	if err = migrateMenuV2(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate menu v2: %w", err)
	}
	if err = migrateMenuOrderV3(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate menu order v3: %w", err)
	}
	if err = migrateGeographyV3(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate geography v3: %w", err)
	}
	if err = migrateVariantNutrition(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate variant nutrition: %w", err)
	}
	if err = migrateShortDashes(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate short dashes: %w", err)
	}
	if err = applyProductImages(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("product images: %w", err)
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

// migrateOrderSource adds the source column to databases created before
// website checkout existed. Existing orders belong to the admin panel.
func migrateOrderSource(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(orders)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	hasSource := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == "source" {
			hasSource = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if hasSource {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE orders ADD COLUMN source TEXT NOT NULL DEFAULT 'admin'`); err != nil {
		return err
	}
	log.Println("migration: orders.source column added")
	return nil
}

// defaultProductImages maps seed products to bundled photos. Food positions use
// the customer's own photos (m01–m44); bar positions keep the previously
// selected stock photos (p38–p77).
var defaultProductImages = map[string]string{
	"zavtraki/Зеленая шакшука с креветками и страчателлой":          "/img/products/m01.jpg",
	"zavtraki/Французский омлет с камчатским крабом":                "/img/products/m02.jpg",
	"zavtraki/Крок месье с лососем":                                 "/img/products/m03.jpg",
	"zakuski/Тар-тар из лосося":                                     "/img/products/m04.jpg",
	"zakuski/Тар-тар из тунца":                                      "/img/products/m05.jpg",
	"zakuski/Гренки чесночные":                                      "/img/products/m06.jpg",
	"zakuski/Риет с лососем и ротти":                                "/img/products/m07.jpg",
	"zakuski/Креветки в панировке":                                  "/img/products/m08.jpg",
	"salaty/Салат панацанелла с креветкой":                          "/img/products/m09.jpg",
	"salaty/Салат с дыней, рукколой и креветкой":                    "/img/products/m10.jpg",
	"salaty/Салат с магаданской креветкой":                          "/img/products/m11.jpg",
	"salaty/Салат с раковыми шейками":                               "/img/products/m12.jpg",
	"strit-fud/Бургер с креветками":                                 "/img/products/m13.jpg",
	"strit-fud/Ролл с креветкой":                                    "/img/products/m14.jpg",
	"strit-fud/Шаурма с крабом":                                     "/img/products/m15.jpg",
	"strit-fud/Сэндвич с лососем":                                   "/img/products/m16.jpg",
	"strit-fud/Сэндвич с тунцом":                                    "/img/products/m17.jpg",
	"strit-fud/Батат":                                               "/img/products/m18.jpg",
	"strit-fud/Картофель фри":                                       "/img/products/m19.jpg",
	"goryachie/Лингвини с креветками":                               "/img/products/m20.jpg",
	"goryachie/Тальятелле с крабом":                                 "/img/products/m21.jpg",
	"goryachie/Мини-кальмары с запечённым картофелем":               "/img/products/m22.jpg",
	"goryachie/Запеченный лосось с брокколи и шпинатом":             "/img/products/m23.jpg",
	"krevetki/Магаданские креветки в томатно-сливочном соусе":       "/img/products/m24.jpg",
	"krevetki/Креветки магаданские в классическом бульоне":          "/img/products/m25.jpg",
	"zharenye-krevetki/Креветки тигровые жареные в сладком чили":    "/img/products/m26.jpg",
	"zharenye-krevetki/Креветки тигровые жареные в устричном соусе": "/img/products/m27.jpg",
	"zharenye-krevetki/Креветки тигровые жареные в чесночной пасте": "/img/products/m28.jpg",
	"krab/Фаланги краба":                                            "/img/products/m29.jpg",
	"plato/Плато на льду":                                           "/img/products/m30.jpg",
	"zhivye-raki/Раки живые":                                        "/img/products/m31.jpg",
	"raki-varenye/Раки вареные в классическом бульоне":              "/img/products/m32.jpg",
	"raki-varenye/Раки вареные в пиве с лаймом":                     "/img/products/m33.jpg",
	"raki-varenye/Раки вареные пикантные":                           "/img/products/m34.jpg",
	"raki-varenye/Раки вареные в пиве с аджикой":                    "/img/products/m32.jpg",
	"raki-varenye/Раки вареные в пиве":                              "/img/products/m32.jpg",
	"raki-zharenye/Раки жареные в азиатском стиле":                  "/img/products/m35.jpg",
	"raki-zharenye/Раки жареные в сливочно-томатном соусе":          "/img/products/m36.jpg",
	"raki-zharenye/Раки жареные в чесноке":                          "/img/products/m37.jpg",
	"raki-zharenye/Раки жареные с чили перцем":                      "/img/products/m38.jpg",
	"raki-zharenye/Раки жареные в сметане с чесноком и зеленью":     "/img/products/m39.jpg",
	"midii/Мидии в белом вине":                                      "/img/products/m40.jpg",
	"midii/Мидии в сливочно-чесночном соусе":                        "/img/products/m41.jpg",
	"midii/Мидии дор блю":                                           "/img/products/m42.jpg",
	"midii/Мидии том ям":                                            "/img/products/m43.jpg",
	"midii/Мидии в томатном соусе":                                  "/img/products/m44.jpg",
	"pivo-razlivnoe/Айингер Лагер Хелль":                            "/img/products/p38.jpg",
	"pivo-razlivnoe/Вогельсбергер Шопхен Хеллес":                    "/img/products/p39.jpg",
	"pivo-razlivnoe/Пауланер – Оридж. Мюнх. Хелль":                  "/img/products/p40.jpg",
	"pivo-razlivnoe/Радебергер Пилснер":                             "/img/products/p41.jpg",
	"pivo-razlivnoe/Хофбр. Траунштайн Хеллес":                       "/img/products/p42.jpg",
	"pivo-razlivnoe/Якобинус Клостербир Хефевайцен":                 "/img/products/p43.jpg",
	"pivo-razlivnoe/Будвайзер Будвар":                               "/img/products/p44.jpg",
	"pivo-razlivnoe/Рогозец Двенадцать":                             "/img/products/p45.jpg",
	"pivo-razlivnoe/Гиннес":                                         "/img/products/p46.jpg",
	"pivo-razlivnoe/Жигули барное EXPORT":                           "/img/products/p47.jpg",
	"pivo-butylochnoe/Айингер Брой-Вайс":                            "/img/products/p48.jpg",
	"pivo-butylochnoe/Вайенштефанер Хефе-Вайсбир":                   "/img/products/p49.jpg",
	"pivo-butylochnoe/Майзель Вайс Оригинал":                        "/img/products/p50.jpg",
	"pivo-butylochnoe/Хакер-Пшорр Мюнхнер Хелль":                    "/img/products/p51.jpg",
	"pivo-butylochnoe/Хофброй Мюнхен Вайс":                          "/img/products/p52.jpg",
	"pivo-butylochnoe/Пауланер Хефе-Вайсбир":                        "/img/products/p53.jpg",
	"pivo-butylochnoe/Францисканер Хефе-Вайсбир":                    "/img/products/p54.jpg",
	"pivo-butylochnoe/Шнайдер Вайс Тап 6":                           "/img/products/p55.jpg",
	"pivo-butylochnoe/Пилснер Урквелл":                              "/img/products/p56.jpg",
	"pivo-butylochnoe/Будвайзер Будвар":                             "/img/products/p57.jpg",
	"pivo-butylochnoe/Козел Премиум":                                "/img/products/p58.jpg",
	"pivo-butylochnoe/Старопрамен Премиум":                          "/img/products/p59.jpg",
	"pivo-butylochnoe/Радегаст Ратар":                               "/img/products/p60.jpg",
	"pivo-butylochnoe/Крушовице Светле":                             "/img/products/p61.jpg",
	"pivo-butylochnoe/Фуллерс Лондон Прайд":                         "/img/products/p62.jpg",
	"pivo-butylochnoe/Фуллерс Индия Пэйл Эль":                       "/img/products/p63.jpg",
	"pivo-butylochnoe/Штигль Гольдбрау":                             "/img/products/p64.jpg",
	"pivo-butylochnoe/Жигули Юбилейное":                             "/img/products/p65.jpg",
	"pivo-butylochnoe/Бочкарев":                                     "/img/products/p66.jpg",
	"pivo-butylochnoe/Циндао":                                       "/img/products/p67.jpg",
	"pivo-bezalkogolnoe/Аугустинер Хеллес Безалкогольное":           "/img/products/p68.jpg",
	"pivo-bezalkogolnoe/Пауланер Вайсбир Безалкогольное":            "/img/products/p69.jpg",
	"pivo-bezalkogolnoe/Битбургер 0,0":                              "/img/products/p70.jpg",
	"pivo-bezalkogolnoe/Майзель Вайс Безалкогольное":                "/img/products/p71.jpg",
	"pivo-bezalkogolnoe/Хайнекен 0.0":                               "/img/products/p72.jpg",
	"sidr/М. Бусто Сидра Дульсе":                                    "/img/products/p73.jpg",
	"sidr/М. Бусто Сидра Сека":                                      "/img/products/p74.jpg",
	"sidr/Сидр де Бретань Брют":                                     "/img/products/p75.jpg",
	"sidr/Сидр д'Азур Артизаналь":                                   "/img/products/p76.jpg",
	"kvas/Квас «Яхонт»":                                             "/img/products/p77.jpg",
}

// applyProductImages fills product photos that are empty or still point at the
// old generic placeholders. Images uploaded or chosen by an administrator are
// never overwritten, and the migration runs only once per database.
func applyProductImages(db *sql.DB) error {
	var applied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='product_images_v2'`).Scan(&applied)
	if applied == "1" {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	updated := 0
	for key, imageURL := range defaultProductImages {
		parts := strings.SplitN(key, "/", 2)
		if len(parts) != 2 {
			continue
		}
		res, err := tx.Exec(`UPDATE products SET image_url=?, updated_at=?
			WHERE name=? AND category_id IN (SELECT id FROM categories WHERE slug=?)
			  AND (TRIM(image_url)='' OR image_url IN ('/img/feature-crayfish.jpg','/img/about-crayfish.jpg'))`,
			imageURL, nowString(), parts[1], parts[0])
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		updated += int(n)
	}
	if _, err = tx.Exec(`INSERT INTO settings(key,value) VALUES('product_images_v2','1') ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if updated > 0 {
		log.Printf("migration: assigned photos to %d products", updated)
	}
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
	Name     string         `json:"name"`
	Weight   string         `json:"weight"`
	Price    int64          `json:"price"`
	SaleMode string         `json:"sale_mode"`
	KBJU     *seedNutrition `json:"kbju"`
}

type seedNutrition struct {
	Calories float64 `json:"calories"`
	Protein  float64 `json:"protein"`
	Fat      float64 `json:"fat"`
	Carbs    float64 `json:"carbs"`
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
		log.Printf("seed: cannot read %q (%v), using embedded menu", seedPath, err)
		seedData = embeddedMenuSeed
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
			var kcal, protein, fat, carbs any
			if v.KBJU != nil {
				kcal, protein, fat, carbs = v.KBJU.Calories, v.KBJU.Protein, v.KBJU.Fat, v.KBJU.Carbs
			}
			if _, err = tx.Exec(`INSERT INTO product_variants(product_id,name,weight,price,sale_mode,available,sort_order,kbju_kcal,kbju_protein,kbju_fat,kbju_carbs) VALUES(?,?,?,?,?,1,?,?,?,?,?)`,
				pid, name, weight, v.Price*100, v.SaleMode, i, kcal, protein, fat, carbs); err != nil {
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
		Address:      moscowDeliveryAddress,
		Hours:        "Ежедневно 10:00 – 23:00",
		DeliveryNote: moscowDeliveryNote,
		VK:           "",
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
