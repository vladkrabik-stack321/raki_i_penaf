package main

import (
	"database/sql"
	"log"
)

// migrateShortDashes replaces long em dashes with shorter en dashes in the
// editable catalog and settings text. It runs once per database so later
// administrator edits are never overwritten.
func migrateShortDashes(db *sql.DB) error {
	var applied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='short_dashes_v1'`).Scan(&applied)
	if applied == "1" {
		return nil
	}

	var productCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&productCount); err != nil {
		return err
	}
	if productCount == 0 {
		// Fresh database: new seeds already contain short dashes.
		_, err := db.Exec(`INSERT INTO settings(key,value) VALUES('short_dashes_v1','1')
			ON CONFLICT(key) DO UPDATE SET value='1'`)
		return err
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	updates := []string{
		`UPDATE settings SET value=replace(value,'—','–') WHERE value LIKE '%—%'`,
		`UPDATE categories SET
			name=replace(name,'—','–'),
			description=replace(description,'—','–')
			WHERE name LIKE '%—%' OR description LIKE '%—%'`,
		`UPDATE products SET
			name=replace(name,'—','–'),
			description=replace(description,'—','–'),
			badge=replace(badge,'—','–')
			WHERE name LIKE '%—%' OR description LIKE '%—%' OR badge LIKE '%—%'`,
		`UPDATE product_variants SET name=replace(name,'—','–') WHERE name LIKE '%—%'`,
		`UPDATE product_preparations SET name=replace(name,'—','–') WHERE name LIKE '%—%'`,
	}
	for _, query := range updates {
		if _, err = tx.Exec(query); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`INSERT INTO settings(key,value) VALUES('short_dashes_v1','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Printf("migration: shortened long dashes")
	return nil
}
