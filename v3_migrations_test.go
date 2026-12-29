package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrateMenuOrderV3(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "v3.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE categories (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		parent_id INTEGER,
		name TEXT NOT NULL,
		slug TEXT NOT NULL,
		sort_order INTEGER NOT NULL DEFAULT 0,
		active INTEGER NOT NULL DEFAULT 1
	);
	CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	INSERT INTO categories(parent_id,name,slug,sort_order,active) VALUES
		(NULL,'Кухня','kuhnya',10,1),
		(NULL,'Морепродукты','moreprodukty',20,1),
		(NULL,'Раки','raki',30,1),
		(NULL,'Бар','bar',40,1),
		(1,'Завтраки','zavtraki',1,1);`); err != nil {
		t.Fatal(err)
	}

	if err = migrateMenuOrderV3(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err = migrateMenuOrderV3(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	rows, err := db.Query(`SELECT slug, sort_order FROM categories WHERE parent_id IS NULL ORDER BY sort_order`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var order []string
	for rows.Next() {
		var slug string
		var sort int
		if err = rows.Scan(&slug, &sort); err != nil {
			t.Fatal(err)
		}
		order = append(order, slug)
	}
	if len(order) != 4 || order[0] != "raki" || order[1] != "kuhnya" || order[2] != "moreprodukty" || order[3] != "bar" {
		t.Fatalf("root order = %v, want [raki kuhnya moreprodukty bar]", order)
	}
	var childSort int
	if err = db.QueryRow(`SELECT sort_order FROM categories WHERE slug='zavtraki'`).Scan(&childSort); err != nil {
		t.Fatal(err)
	}
	if childSort != 1 {
		t.Fatalf("leaf sort changed to %d", childSort)
	}
}

func TestMigrateGeographyV3(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "geo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	INSERT INTO settings(key,value) VALUES
		('address','Москва ·доставка по городу'),
		('delivery_note','Доставка по городу. Стоимость и зону доставки уточнит оператор по телефону.'),
		('hours','Ежедневно 10:00 - 22:00'),
		('phone','+7 (903) 979-13-60');`); err != nil {
		t.Fatal(err)
	}

	if err = migrateGeographyV3(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err = migrateGeographyV3(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	checks := map[string]string{
		"address":       moscowDeliveryAddress,
		"delivery_note": moscowDeliveryNote,
		"hours":         "Ежедневно 10:00 - 22:00",
		"phone":         "+7 (903) 979-13-60",
	}
	for key, want := range checks {
		var got string
		if err = db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&got); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	// Once applied, an administrator's later custom text must not be overwritten.
	if _, err = db.Exec(`UPDATE settings SET value='Москва, Хамовники' WHERE key='address'`); err != nil {
		t.Fatal(err)
	}
	if err = migrateGeographyV3(db); err != nil {
		t.Fatal(err)
	}
	var custom string
	if err = db.QueryRow(`SELECT value FROM settings WHERE key='address'`).Scan(&custom); err != nil {
		t.Fatal(err)
	}
	if custom != "Москва, Хамовники" {
		t.Fatalf("custom address overwritten: %q", custom)
	}
}
