package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
)

// ensureVariantNutritionColumns adds KBJU columns to databases created before
// nutrition data was added. Fresh databases already get them from schemaSQL.
func ensureVariantNutritionColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(product_variants)`)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err = rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		has[name] = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, col := range []string{"kbju_kcal", "kbju_protein", "kbju_fat", "kbju_carbs"} {
		if has[col] {
			continue
		}
		if _, err = db.Exec(`ALTER TABLE product_variants ADD COLUMN ` + col + ` REAL`); err != nil {
			return err
		}
	}
	return nil
}

// migrateVariantNutrition fills per-100g KBJU values from the customer's
// spreadsheet (embedded in menu_seed.json) into existing product variants.
// It runs once per database (setting nutrition_v4). Fresh databases receive
// the values directly from seedIfNeeded.
func migrateVariantNutrition(db *sql.DB) error {
	if err := ensureVariantNutritionColumns(db); err != nil {
		return err
	}
	var applied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='nutrition_v4'`).Scan(&applied)
	if applied == "1" {
		return nil
	}

	var productCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&productCount); err != nil {
		return err
	}
	if productCount == 0 {
		_, err := db.Exec(`INSERT INTO settings(key,value) VALUES('nutrition_v4','1') ON CONFLICT(key) DO UPDATE SET value='1'`)
		return err
	}

	var catalog seedFile
	if err := json.Unmarshal(embeddedMenuSeed, &catalog); err != nil {
		return fmt.Errorf("embedded menu seed: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	updated := 0
	for _, p := range catalog.Products {
		for _, v := range p.Variants {
			if v.KBJU == nil {
				continue
			}
			var pid int64
			err := tx.QueryRow(`SELECT p.id FROM products p
				JOIN categories c ON c.id = p.category_id
				WHERE c.slug = ? AND p.name = ? LIMIT 1`, p.Category, p.Name).Scan(&pid)
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil {
				return err
			}
			name := v.Name
			if name == "" {
				name = "Порция"
			}
			res, err := tx.Exec(`UPDATE product_variants
				SET kbju_kcal=?, kbju_protein=?, kbju_fat=?, kbju_carbs=?
				WHERE product_id=? AND name=? AND TRIM(weight)=? AND kbju_kcal IS NULL`,
				v.KBJU.Calories, v.KBJU.Protein, v.KBJU.Fat, v.KBJU.Carbs,
				pid, name, v.Weight)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			updated += int(n)
		}
	}

	if _, err = tx.Exec(`INSERT INTO settings(key,value) VALUES('nutrition_v4','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Printf("migration: KBJU added to %d variants", updated)
	return nil
}
