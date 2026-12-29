package main

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"
)

func TestMigrateVariantNutritionAddsColumnsAndFillsKBJU(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`
		CREATE TABLE categories (id INTEGER PRIMARY KEY, parent_id INTEGER, name TEXT, slug TEXT);
		CREATE TABLE products (id INTEGER PRIMARY KEY, category_id INTEGER, name TEXT);
		CREATE TABLE product_variants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			product_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			weight TEXT NOT NULL DEFAULT '',
			price INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO categories(id,parent_id,name,slug) VALUES (1,NULL,'Раки','raki'),(2,1,'Живые раки','zhivye-raki');
		INSERT INTO products(id,category_id,name) VALUES (1,2,'Раки живые');
		INSERT INTO product_variants(id,product_id,name,weight,price) VALUES
			(1,1,'M 40/60','1 кг',300000),
			(2,1,'L 60/80','1 кг',350000);
	`); err != nil {
		t.Fatal(err)
	}

	if err = migrateVariantNutrition(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Second run must be a no-op and keep values untouched.
	if _, err = db.Exec(`UPDATE product_variants SET kbju_kcal=123.4 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if err = migrateVariantNutrition(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	var kcal, protein, fat, carbs float64
	if err = db.QueryRow(`SELECT kbju_kcal,kbju_protein,kbju_fat,kbju_carbs FROM product_variants WHERE id=1`).
		Scan(&kcal, &protein, &fat, &carbs); err != nil {
		t.Fatal(err)
	}
	if kcal != 123.4 {
		t.Fatalf("idempotent migration overwrote kcal: %v", kcal)
	}
	if err = db.QueryRow(`SELECT kbju_kcal,kbju_protein,kbju_fat,kbju_carbs FROM product_variants WHERE id=2`).
		Scan(&kcal, &protein, &fat, &carbs); err != nil {
		t.Fatal(err)
	}
	want := []float64{66.9, 13.95, 0.7, 1.2}
	got := []float64{kcal, protein, fat, carbs}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("KBJU variant 2 = %v, want %v", got, want)
		}
	}
	var flag string
	if err = db.QueryRow(`SELECT value FROM settings WHERE key='nutrition_v4'`).Scan(&flag); err != nil {
		t.Fatal(err)
	}
	if flag != "1" {
		t.Fatalf("nutrition_v4 = %q", flag)
	}
}
