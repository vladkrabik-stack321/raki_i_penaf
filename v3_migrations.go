package main

import (
	"database/sql"
	"log"
)

const (
	moscowDeliveryAddress = "Москва и Московская область"
	moscowDeliveryNote    = "Доставка по Москве и Московской области. Стоимость и зону доставки уточнит оператор по телефону."
)

// migrateMenuOrderV3 puts «Раки» first among the root menu categories while
// keeping the other root sections in a stable order. Runs once per database.
func migrateMenuOrderV3(db *sql.DB) error {
	var applied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='menu_order_v3'`).Scan(&applied)
	if applied == "1" {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.Exec(`UPDATE categories SET sort_order = CASE slug
		WHEN 'raki' THEN 10
		WHEN 'kuhnya' THEN 20
		WHEN 'moreprodukty' THEN 30
		WHEN 'bar' THEN 40
		ELSE sort_order END
		WHERE parent_id IS NULL AND slug IN ('raki','kuhnya','moreprodukty','bar')`); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO settings(key,value) VALUES('menu_order_v3','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Printf("migration: menu order v3 (Раки first)")
	return nil
}

// migrateGeographyV3 replaces the old city wording in saved site settings with
// Moscow and Moscow Oblast. Only legacy/default wording is touched; custom
// administrator text that already names another region is preserved.
func migrateGeographyV3(db *sql.DB) error {
	var applied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='geography_v3'`).Scan(&applied)
	if applied == "1" {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.Exec(`UPDATE settings SET value=?
		WHERE key='address' AND (
			value LIKE '%Тюмен%' OR value LIKE '%по городу%' OR TRIM(value)='' OR value='Москва'
		)`, moscowDeliveryAddress); err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE settings SET value=?
		WHERE key='delivery_note' AND (
			value LIKE '%Тюмен%' OR value LIKE '%по городу%' OR TRIM(value)=''
		)`, moscowDeliveryNote); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO settings(key,value) VALUES('geography_v3','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Printf("migration: geography v3 (Москва и Московская область)")
	return nil
}
