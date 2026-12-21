package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// embeddedMenuSeed is the source of truth for the customer's menu. It is used
// for one-time migration of existing databases and as a fallback for fresh
// installs when the external seed file is unavailable.
//
//go:embed data/menu_seed.json
var embeddedMenuSeed []byte

// migrateMenuV2 replaces the food catalog with the exact menu from the
// customer's spreadsheet. Bar categories/products, orders, staff, settings and
// uploads are left untouched. Runs once per database (setting menu_v2).
func migrateMenuV2(db *sql.DB) error {
	var applied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='menu_v2'`).Scan(&applied)
	if applied == "1" {
		return nil
	}

	var productCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&productCount); err != nil {
		return err
	}
	if productCount == 0 {
		// Fresh database: seedIfNeeded will import the updated seed file.
		_, err := db.Exec(`INSERT INTO settings(key,value) VALUES('menu_v2','1') ON CONFLICT(key) DO UPDATE SET value='1'`)
		return err
	}

	var catalog seedFile
	if err := json.Unmarshal(embeddedMenuSeed, &catalog); err != nil {
		return fmt.Errorf("embedded menu seed: %w", err)
	}

	bySlug := make(map[string]seedCategory, len(catalog.Categories))
	for _, c := range catalog.Categories {
		bySlug[c.Slug] = c
	}
	isBar := func(slug string) bool {
		seen := 0
		for slug != "" && seen < 16 {
			if slug == "bar" {
				return true
			}
			c, ok := bySlug[slug]
			if !ok || c.Parent == nil {
				return false
			}
			slug = *c.Parent
			seen++
		}
		return false
	}

	foodSlugs := make(map[string]bool)
	foodCategories := make([]seedCategory, 0, len(catalog.Categories))
	for _, c := range catalog.Categories {
		if isBar(c.Slug) {
			continue
		}
		foodSlugs[c.Slug] = true
		foodCategories = append(foodCategories, c)
	}

	// Collect existing food category ids: all descendants of the three food
	// roots plus any category whose slug belongs to the new food menu.
	type catRow struct {
		id       int64
		parentID sql.NullInt64
		slug     string
	}
	rows, err := db.Query(`SELECT id, parent_id, slug FROM categories`)
	if err != nil {
		return err
	}
	var cats []catRow
	children := map[int64][]int64{}
	for rows.Next() {
		var c catRow
		if err := rows.Scan(&c.id, &c.parentID, &c.slug); err != nil {
			rows.Close()
			return err
		}
		cats = append(cats, c)
		if c.parentID.Valid {
			children[c.parentID.Int64] = append(children[c.parentID.Int64], c.id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	deleteSet := map[int64]bool{}
	var mark func(id int64)
	mark = func(id int64) {
		if deleteSet[id] {
			return
		}
		deleteSet[id] = true
		for _, child := range children[id] {
			mark(child)
		}
	}
	for _, c := range cats {
		if c.slug == "raki" || c.slug == "moreprodukty" || c.slug == "kuhnya" || foodSlugs[c.slug] {
			mark(c.id)
		}
	}
	ids := make([]int64, 0, len(deleteSet))
	for id := range deleteSet {
		ids = append(ids, id)
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	insertedProducts := 0
	if len(ids) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		if _, err := tx.Exec(`DELETE FROM cart_items WHERE variant_id IN (
			SELECT v.id FROM product_variants v JOIN products p ON p.id=v.product_id
			WHERE p.category_id IN (`+ph+`))`, args...); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM products WHERE category_id IN (`+ph+`)`, args...); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM categories WHERE id IN (`+ph+`)`, args...); err != nil {
			return err
		}
	}

	catIDs := map[string]int64{}
	for _, c := range foodCategories {
		var parent any
		if c.Parent != nil {
			id, ok := catIDs[*c.Parent]
			if !ok {
				return fmt.Errorf("menu migration: parent %q is not defined before %q", *c.Parent, c.Slug)
			}
			parent = id
		}
		res, err := tx.Exec(`INSERT INTO categories(parent_id,name,slug,description,sort_order,active) VALUES(?,?,?,?,?,1)`,
			parent, c.Name, c.Slug, c.Description, c.Sort)
		if err != nil {
			return fmt.Errorf("menu migration category %s: %w", c.Slug, err)
		}
		id, _ := res.LastInsertId()
		catIDs[c.Slug] = id
	}

	for _, p := range catalog.Products {
		catID, ok := catIDs[p.Category]
		if !ok {
			continue // bar product, kept as-is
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
			return fmt.Errorf("menu migration product %s: %w", p.Name, err)
		}
		pid, _ := res.LastInsertId()
		for i, v := range p.Variants {
			weight := strings.TrimSpace(v.Weight)
			name := strings.TrimSpace(v.Name)
			if name == "" {
				name = "Порция"
			}
			if _, err := tx.Exec(`INSERT INTO product_variants(product_id,name,weight,price,sale_mode,available,sort_order) VALUES(?,?,?,?,?,1,?)`,
				pid, name, weight, v.Price*100, v.SaleMode, i); err != nil {
				return fmt.Errorf("menu migration variant %s: %w", p.Name, err)
			}
		}
		for i, prep := range p.Preparations {
			prep = strings.TrimSpace(prep)
			if prep == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO product_preparations(product_id,name,sort_order,active) VALUES(?,?,?,1)`, pid, prep, i); err != nil {
				return err
			}
		}
		insertedProducts++
	}

	if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES('menu_v2','1') ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("migration: menu v2 rebuilt (%d food categories, %d food products)", len(foodCategories), insertedProducts)
	return nil
}
