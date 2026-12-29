package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrateShortDashesReplacesAndRunsOnce(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`
		CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		CREATE TABLE categories (id INTEGER PRIMARY KEY, name TEXT, description TEXT);
		CREATE TABLE products (id INTEGER PRIMARY KEY, name TEXT, description TEXT, badge TEXT);
		CREATE TABLE product_variants (id INTEGER PRIMARY KEY, name TEXT);
		CREATE TABLE product_preparations (id INTEGER PRIMARY KEY, name TEXT);
		INSERT INTO settings(key,value) VALUES
			('hours','Ежедневно 10:00 — 22:00'),
			('address','Москва и Московская область');
		INSERT INTO categories(id,name,description) VALUES (1,'Раки — живые','Раки — отборные');
		INSERT INTO products(id,name,description,badge) VALUES (1,'Пауланер — Оридж. Мюнх. Хелль','Светлое — вкусное','Хит — новинка');
		INSERT INTO product_variants(id,name) VALUES (1,'M — 40/60');
		INSERT INTO product_preparations(id,name) VALUES (1,'Варка — классическая');
	`); err != nil {
		t.Fatal(err)
	}

	if err = migrateShortDashes(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Simulate a later admin edit and ensure the one-time migration keeps it.
	if _, err = db.Exec(`UPDATE settings SET value='Ежедневно 10:00 — 23:00' WHERE key='hours'`); err != nil {
		t.Fatal(err)
	}
	if err = migrateShortDashes(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	check := func(query, want string) {
		t.Helper()
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", query, got, want)
		}
	}
	check(`SELECT value FROM settings WHERE key='hours'`, "Ежедневно 10:00 — 23:00")
	check(`SELECT value FROM settings WHERE key='address'`, "Москва и Московская область")
	check(`SELECT name FROM categories WHERE id=1`, "Раки – живые")
	check(`SELECT description FROM categories WHERE id=1`, "Раки – отборные")
	check(`SELECT name FROM products WHERE id=1`, "Пауланер – Оридж. Мюнх. Хелль")
	check(`SELECT description FROM products WHERE id=1`, "Светлое – вкусное")
	check(`SELECT badge FROM products WHERE id=1`, "Хит – новинка")
	check(`SELECT name FROM product_variants WHERE id=1`, "M – 40/60")
	check(`SELECT name FROM product_preparations WHERE id=1`, "Варка – классическая")
	var flag string
	if err = db.QueryRow(`SELECT value FROM settings WHERE key='short_dashes_v1'`).Scan(&flag); err != nil {
		t.Fatal(err)
	}
	if flag != "1" {
		t.Fatalf("short_dashes_v1 = %q", flag)
	}
}
