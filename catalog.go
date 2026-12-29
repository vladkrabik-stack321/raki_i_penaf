package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type dbQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type productFilter struct {
	CategorySlug         string
	CategoryID           int64
	Search               string
	FeaturedOnly         bool
	AvailableOnly        bool
	IncludeInactive      bool
	ActiveCategoriesOnly bool
	Limit                int
	Offset               int
}

const productSelect = `
SELECT p.id, p.category_id, COALESCE(c.name,''), COALESCE(c.slug,''),
       COALESCE(pc.name,''), COALESCE(pc.slug,''),
       p.name, p.description, p.price_min, p.price_max, p.price_display,
       p.image_url, p.badge, p.available, p.featured, p.sort_order,
       p.created_at, p.updated_at
FROM products p
LEFT JOIN categories c ON c.id = p.category_id
LEFT JOIN categories pc ON pc.id = c.parent_id`

func queryProducts(ctx context.Context, q dbQuerier, f productFilter) ([]Product, error) {
	where := []string{"1=1"}
	args := []any{}
	if !f.IncludeInactive {
		where = append(where, "p.available = 1")
	}
	if f.CategoryID > 0 {
		where = append(where, "p.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.CategorySlug != "" {
		where = append(where, "(c.slug = ? OR pc.slug = ?)")
		args = append(args, f.CategorySlug, f.CategorySlug)
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		where = append(where, "(p.name LIKE ? OR p.description LIKE ?)")
		args = append(args, like, like)
	}
	if f.FeaturedOnly {
		where = append(where, "p.featured = 1")
	}
	if f.AvailableOnly {
		where = append(where, "p.available = 1")
	}
	if f.ActiveCategoriesOnly {
		where = append(where, "c.active = 1", "(pc.id IS NULL OR pc.active = 1)")
	}
	query := productSelect + " WHERE " + strings.Join(where, " AND ") +
		" ORDER BY COALESCE(pc.sort_order, c.sort_order, 999), COALESCE(c.sort_order, 999), p.sort_order, p.id"
	if f.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, f.Limit)
		if f.Offset > 0 {
			query += " OFFSET ?"
			args = append(args, f.Offset)
		}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	products := make([]Product, 0, 32)
	ids := []int64{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		products = append(products, p)
		ids = append(ids, p.ID)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(products) == 0 {
		return products, nil
	}
	variants, err := loadVariantsFor(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	preparations, err := loadPreparationsFor(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for i := range products {
		products[i].Variants = variants[products[i].ID]
		products[i].Preparations = preparations[products[i].ID]
	}
	return products, nil
}

func scanProduct(rows *sql.Rows) (Product, error) {
	var p Product
	var available, featured int
	err := rows.Scan(&p.ID, &p.CategoryID, &p.Category, &p.CategorySlug,
		&p.Group, &p.GroupSlug, &p.Name, &p.Description,
		&p.PriceMin, &p.PriceMax, &p.PriceDisplay,
		&p.ImageURL, &p.Badge, &available, &featured, &p.SortOrder,
		&p.CreatedAt, &p.UpdatedAt)
	p.Available = available == 1
	p.Featured = featured == 1
	if p.PriceDisplay == "" {
		p.PriceDisplay = displayPrice(p.PriceMin, p.PriceMax)
	}
	return p, err
}

func scanProductRow(row *sql.Row) (Product, error) {
	var p Product
	var available, featured int
	err := row.Scan(&p.ID, &p.CategoryID, &p.Category, &p.CategorySlug,
		&p.Group, &p.GroupSlug, &p.Name, &p.Description,
		&p.PriceMin, &p.PriceMax, &p.PriceDisplay,
		&p.ImageURL, &p.Badge, &available, &featured, &p.SortOrder,
		&p.CreatedAt, &p.UpdatedAt)
	p.Available = available == 1
	p.Featured = featured == 1
	if p.PriceDisplay == "" {
		p.PriceDisplay = displayPrice(p.PriceMin, p.PriceMax)
	}
	return p, err
}

func loadVariantsFor(ctx context.Context, q dbQuerier, ids []int64) (map[int64][]ProductVariant, error) {
	out := map[int64][]ProductVariant{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := q.QueryContext(ctx, `SELECT id, product_id, name, weight, price, sale_mode, available, sort_order,
		kbju_kcal, kbju_protein, kbju_fat, kbju_carbs
		FROM product_variants WHERE product_id IN (`+placeholders+`)
		ORDER BY product_id, sort_order, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v ProductVariant
		var pid int64
		var available int
		var kcal, protein, fat, carbs sql.NullFloat64
		if err := rows.Scan(&v.ID, &pid, &v.Name, &v.Weight, &v.Price, &v.SaleMode, &available, &v.SortOrder,
			&kcal, &protein, &fat, &carbs); err != nil {
			return nil, err
		}
		v.Available = available == 1
		if kcal.Valid && protein.Valid && fat.Valid && carbs.Valid {
			v.KBJU = &Nutrition{Calories: kcal.Float64, Protein: protein.Float64, Fat: fat.Float64, Carbs: carbs.Float64}
		}
		out[pid] = append(out[pid], v)
	}
	return out, rows.Err()
}

func loadPreparationsFor(ctx context.Context, q dbQuerier, ids []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := q.QueryContext(ctx, `SELECT product_id, name FROM product_preparations
		WHERE active=1 AND product_id IN (`+placeholders+`) ORDER BY sort_order, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var name string
		if err := rows.Scan(&pid, &name); err != nil {
			return nil, err
		}
		out[pid] = append(out[pid], name)
	}
	return out, rows.Err()
}

func listCategories(ctx context.Context, q dbQuerier, activeOnly bool) ([]Category, error) {
	query := `SELECT c.id, c.parent_id, c.name, c.slug, c.description, c.sort_order, c.active,
		(SELECT COUNT(*) FROM products p WHERE p.category_id = c.id`
	if activeOnly {
		query += ` AND p.available = 1`
	}
	query += `) FROM categories c`
	if activeOnly {
		query += ` WHERE c.active = 1`
	}
	query += ` ORDER BY c.sort_order, c.id`
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	categories := make([]Category, 0, 24)
	for rows.Next() {
		var c Category
		var parent sql.NullInt64
		var active int
		if err := rows.Scan(&c.ID, &parent, &c.Name, &c.Slug, &c.Description, &c.SortOrder, &active, &c.ProductCount); err != nil {
			return nil, err
		}
		if parent.Valid {
			id := parent.Int64
			c.ParentID = &id
		}
		c.Active = active == 1
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

func buildCategoryTree(flat []Category) []Category {
	children := map[int64][]Category{}
	roots := []Category{}
	for _, c := range flat {
		if c.ParentID == nil {
			roots = append(roots, c)
		} else {
			children[*c.ParentID] = append(children[*c.ParentID], c)
		}
	}
	for i := range roots {
		roots[i].Children = children[roots[i].ID]
	}
	return roots
}

func (a *App) handlePublicCategories(w http.ResponseWriter, r *http.Request) {
	flat, err := listCategories(r.Context(), a.db, true)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить категории")
		return
	}
	writeJSON(w, http.StatusOK, buildCategoryTree(flat))
}

func (a *App) handlePublicProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := productFilter{
		CategorySlug:         strings.TrimSpace(q.Get("category")),
		Search:               strings.TrimSpace(q.Get("q")),
		FeaturedOnly:         q.Get("featured") == "1",
		AvailableOnly:        true,
		ActiveCategoriesOnly: true,
	}
	if v := q.Get("limit"); v != "" {
		f.Limit = clampInt(atoiDefault(v, 0), 0, 200)
	}
	products, err := queryProducts(r.Context(), a.db, f)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить меню")
		return
	}
	writeJSON(w, http.StatusOK, products)
}

func (a *App) handlePublicProduct(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	p, err := scanProductRow(a.db.QueryRowContext(r.Context(), productSelect+` WHERE p.id=? AND p.available=1
		AND c.active=1 AND (pc.id IS NULL OR pc.active=1)`, id))
	if err != nil {
		fail(w, http.StatusNotFound, "товар не найден")
		return
	}
	variants, _ := loadVariantsFor(r.Context(), a.db, []int64{p.ID})
	preps, _ := loadPreparationsFor(r.Context(), a.db, []int64{p.ID})
	p.Variants = variants[p.ID]
	p.Preparations = preps[p.ID]
	writeJSON(w, http.StatusOK, p)
}

func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

// ---------- Admin categories ----------

func (a *App) handleAdminCategories(w http.ResponseWriter, r *http.Request) {
	flat, err := listCategories(r.Context(), a.db, false)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить категории")
		return
	}
	options := make([]CategoryOption, 0, len(flat))
	names := map[int64]string{}
	for _, c := range flat {
		names[c.ID] = c.Name
	}
	for _, c := range flat {
		path := c.Name
		if c.ParentID != nil {
			path = names[*c.ParentID] + " / " + c.Name
		}
		options = append(options, CategoryOption{
			ID: c.ID, ParentID: c.ParentID, Name: c.Name, Slug: c.Slug,
			Path: path, Active: c.Active,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": flat, "options": options})
}

func (a *App) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var in CategoryInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = trimLen(in.Name, 120)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "укажите название категории")
		return
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = slugify(in.Name)
	} else {
		slug = slugify(slug)
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	var parent any
	if in.ParentID != nil && *in.ParentID > 0 {
		var exists int
		if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM categories WHERE id=?`, *in.ParentID).Scan(&exists); err != nil || exists == 0 {
			fail(w, http.StatusBadRequest, "родительская категория не найдена")
			return
		}
		parent = *in.ParentID
	}
	res, err := a.db.ExecContext(r.Context(), `INSERT INTO categories(parent_id,name,slug,description,sort_order,active)
		VALUES(?,?,?,?,?,?)`, parent, in.Name, slug, strings.TrimSpace(in.Description), in.SortOrder, boolToInt(active))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			fail(w, http.StatusConflict, "категория с таким slug уже существует")
			return
		}
		fail(w, http.StatusInternalServerError, "не удалось создать категорию")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "slug": slug})
}

func (a *App) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var in CategoryInput
	if !decodeJSON(w, r, &in) {
		return
	}
	var currentName, currentSlug, currentDesc string
	var currentSort, currentActive int
	var currentParent sql.NullInt64
	err = a.db.QueryRowContext(r.Context(), `SELECT parent_id,name,slug,description,sort_order,active FROM categories WHERE id=?`, id).
		Scan(&currentParent, &currentName, &currentSlug, &currentDesc, &currentSort, &currentActive)
	if err != nil {
		fail(w, http.StatusNotFound, "категория не найдена")
		return
	}
	if strings.TrimSpace(in.Name) != "" {
		currentName = trimLen(in.Name, 120)
	}
	if strings.TrimSpace(in.Slug) != "" {
		currentSlug = slugify(in.Slug)
	}
	currentDesc = strings.TrimSpace(in.Description)
	currentSort = in.SortOrder
	if in.Active != nil {
		currentActive = boolToInt(*in.Active)
	}
	parent := any(nil)
	if currentParent.Valid {
		parent = currentParent.Int64
	}
	if in.ParentID != nil {
		if *in.ParentID == 0 {
			parent = nil
		} else if *in.ParentID == id {
			fail(w, http.StatusBadRequest, "категория не может быть родителем самой себе")
			return
		} else {
			parent = *in.ParentID
		}
	}
	_, err = a.db.ExecContext(r.Context(), `UPDATE categories SET parent_id=?, name=?, slug=?, description=?, sort_order=?, active=? WHERE id=?`,
		parent, currentName, currentSlug, currentDesc, currentSort, currentActive, id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить категорию")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var products, children int
	_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM products WHERE category_id=?`, id).Scan(&products)
	_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM categories WHERE parent_id=?`, id).Scan(&children)
	if products > 0 || children > 0 {
		fail(w, http.StatusConflict, "нельзя удалить категорию, пока в ней есть товары или подкатегории")
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM categories WHERE id=?`, id); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось удалить категорию")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- Admin products ----------

func (a *App) handleAdminProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := productFilter{
		CategorySlug:    strings.TrimSpace(q.Get("category")),
		Search:          strings.TrimSpace(q.Get("q")),
		IncludeInactive: true,
	}
	if id := q.Get("category_id"); id != "" {
		f.CategoryID, _ = parseID(id)
	}
	products, err := queryProducts(r.Context(), a.db, f)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить товары")
		return
	}
	writeJSON(w, http.StatusOK, products)
}

func validateProductInput(in *ProductInput) error {
	in.Name = trimLen(in.Name, 200)
	if in.Name == "" {
		return errors.New("укажите название товара")
	}
	if in.CategoryID <= 0 {
		return errors.New("выберите категорию")
	}
	if len(in.Variants) == 0 {
		return errors.New("добавьте хотя бы один вариант цены")
	}
	for i := range in.Variants {
		v := &in.Variants[i]
		v.Name = trimLen(v.Name, 120)
		if v.Name == "" {
			v.Name = "Порция"
		}
		if v.Price < 0 {
			return errors.New("цена не может быть отрицательной")
		}
		if v.KBJU != nil && (v.KBJU.Calories < 0 || v.KBJU.Protein < 0 || v.KBJU.Fat < 0 || v.KBJU.Carbs < 0) {
			return errors.New("значения КБЖУ не могут быть отрицательными")
		}
	}
	return nil
}

func nutritionValues(k *Nutrition) (kcal, protein, fat, carbs any) {
	if k == nil {
		return nil, nil, nil, nil
	}
	return k.Calories, k.Protein, k.Fat, k.Carbs
}

func (a *App) saveProductVariants(ctx context.Context, tx *sql.Tx, productID int64, variants []ProductVariantInput) (min, max int64, err error) {
	keep := []int64{}
	for i, v := range variants {
		available := true
		if v.Available != nil {
			available = *v.Available
		}
		kcal, protein, fat, carbs := nutritionValues(v.KBJU)
		if v.ID > 0 {
			res, e := tx.ExecContext(ctx, `UPDATE product_variants SET name=?, weight=?, price=?, sale_mode=?, available=?, sort_order=?,
				kbju_kcal=?, kbju_protein=?, kbju_fat=?, kbju_carbs=?
				WHERE id=? AND product_id=?`, v.Name, strings.TrimSpace(v.Weight), v.Price, v.SaleMode, boolToInt(available), i,
				kcal, protein, fat, carbs, v.ID, productID)
			if e != nil {
				return 0, 0, e
			}
			if n, _ := res.RowsAffected(); n > 0 {
				keep = append(keep, v.ID)
			}
		} else {
			res, e := tx.ExecContext(ctx, `INSERT INTO product_variants(product_id,name,weight,price,sale_mode,available,sort_order,kbju_kcal,kbju_protein,kbju_fat,kbju_carbs)
				VALUES(?,?,?,?,?,?,?,?,?,?,?)`, productID, v.Name, strings.TrimSpace(v.Weight), v.Price, v.SaleMode, boolToInt(available), i,
				kcal, protein, fat, carbs)
			if e != nil {
				return 0, 0, e
			}
			id, _ := res.LastInsertId()
			keep = append(keep, id)
		}
		if min == 0 || v.Price < min {
			min = v.Price
		}
		if v.Price > max {
			max = v.Price
		}
	}
	if len(keep) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(keep)), ",")
		args := []any{productID}
		for _, id := range keep {
			args = append(args, id)
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM product_variants WHERE product_id=? AND id NOT IN (`+placeholders+`)`, args...); err != nil {
			return 0, 0, err
		}
	}
	return min, max, nil
}

func (a *App) savePreparationsTx(ctx context.Context, tx *sql.Tx, productID int64, preparations []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_preparations WHERE product_id=?`, productID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i, name := range preparations {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO product_preparations(product_id,name,sort_order,active) VALUES(?,?,?,1)`,
			productID, name, i); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in ProductInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := validateProductInput(&in); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось начать транзакцию")
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(r.Context(), `INSERT INTO products(category_id,name,description,price_min,price_max,price_display,image_url,badge,available,featured,sort_order)
		VALUES(?,?,?,0,0,'',?,?,?,?,?)`,
		in.CategoryID, in.Name, strings.TrimSpace(in.Description),
		strings.TrimSpace(in.ImageURL), strings.TrimSpace(in.Badge), boolToInt(in.Available == nil || *in.Available),
		boolToInt(in.Featured), in.SortOrder)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось создать товар")
		return
	}
	pid, _ := res.LastInsertId()
	min2, max2, err := a.saveProductVariants(r.Context(), tx, pid, in.Variants)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить варианты")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `UPDATE products SET price_min=?, price_max=?, price_display=? WHERE id=?`,
		min2, max2, displayPrice(min2, max2), pid); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить цены")
		return
	}
	if err = a.savePreparationsTx(r.Context(), tx, pid, in.Preparations); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить способы приготовления")
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить товар")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": pid})
}

func (a *App) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var in ProductInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := validateProductInput(&in); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось начать транзакцию")
		return
	}
	defer tx.Rollback()
	min, max, err := a.saveProductVariants(r.Context(), tx, id, in.Variants)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить варианты")
		return
	}
	available := true
	if in.Available != nil {
		available = *in.Available
	}
	res, err := tx.ExecContext(r.Context(), `UPDATE products SET category_id=?, name=?, description=?, price_min=?, price_max=?, price_display=?,
		image_url=?, badge=?, available=?, featured=?, sort_order=?, updated_at=? WHERE id=?`,
		in.CategoryID, in.Name, strings.TrimSpace(in.Description), min, max, displayPrice(min, max),
		strings.TrimSpace(in.ImageURL), strings.TrimSpace(in.Badge), boolToInt(available), boolToInt(in.Featured),
		in.SortOrder, nowString(), id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить товар")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "товар не найден")
		return
	}
	if err = a.savePreparationsTx(r.Context(), tx, id, in.Preparations); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить способы приготовления")
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить товар")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleDeleteProduct(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	res, err := a.db.ExecContext(r.Context(), `DELETE FROM products WHERE id=?`, id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось удалить товар")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "товар не найден")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleAdminProductVariants(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	variants, err := loadVariantsFor(r.Context(), a.db, []int64{id})
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить варианты")
		return
	}
	if variants[id] == nil {
		variants[id] = []ProductVariant{}
	}
	writeJSON(w, http.StatusOK, variants[id])
}

func (a *App) handleAdminPreparations(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	preps, err := loadPreparationsFor(r.Context(), a.db, []int64{id})
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить способы приготовления")
		return
	}
	if preps[id] == nil {
		preps[id] = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"preparations": preps[id]})
}

func (a *App) handleSavePreparations(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var in struct {
		Preparations []string `json:"preparations"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось начать транзакцию")
		return
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM products WHERE id=?`, id).Scan(&exists); err != nil || exists == 0 {
		fail(w, http.StatusNotFound, "товар не найден")
		return
	}
	if err = a.savePreparationsTx(r.Context(), tx, id, in.Preparations); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить способы приготовления")
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить способы приготовления")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

var _ = fmt.Sprintf
