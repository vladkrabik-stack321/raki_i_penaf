package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

func cartTokenFromRequest(r *http.Request) string {
	token := strings.TrimSpace(r.Header.Get("X-Cart-Token"))
	if token == "" {
		if c, err := r.Cookie("raki_cart"); err == nil {
			token = strings.TrimSpace(c.Value)
		}
	}
	if len(token) > 128 {
		token = token[:128]
	}
	return token
}

func (a *App) createCart(ctx context.Context) (int64, string, error) {
	for attempt := 0; attempt < 3; attempt++ {
		token, err := randomHex(18)
		if err != nil {
			return 0, "", err
		}
		res, err := a.db.ExecContext(ctx, `INSERT INTO carts(token) VALUES(?)`, token)
		if err != nil {
			continue
		}
		id, _ := res.LastInsertId()
		return id, token, nil
	}
	return 0, "", errors.New("cannot create cart")
}

func (a *App) findCart(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, sql.ErrNoRows
	}
	var id int64
	err := a.db.QueryRowContext(ctx, `SELECT id FROM carts WHERE token=?`, token).Scan(&id)
	return id, err
}

// ensureCart returns the cart for the request token, creating one when needed.
func (a *App) ensureCart(ctx context.Context, token string) (int64, string, error) {
	if id, err := a.findCart(ctx, token); err == nil {
		return id, token, nil
	}
	return a.createCart(ctx)
}

func (a *App) loadCart(ctx context.Context, cartID int64) (Cart, error) {
	cart := Cart{Items: []CartItem{}}
	if cartID == 0 {
		return cart, nil
	}
	rows, err := a.db.QueryContext(ctx, `
		SELECT ci.id, ci.quantity, ci.preparation,
		       v.id, v.name, v.price, v.available,
		       p.id, p.name, p.image_url, p.available,
		       COALESCE(c.active, 0), COALESCE(pc.active, 1)
		FROM cart_items ci
		JOIN product_variants v ON v.id = ci.variant_id
		JOIN products p ON p.id = v.product_id
		LEFT JOIN categories c ON c.id = p.category_id
		LEFT JOIN categories pc ON pc.id = c.parent_id
		WHERE ci.cart_id = ?
		ORDER BY ci.id`, cartID)
	if err != nil {
		return cart, err
	}
	defer rows.Close()
	for rows.Next() {
		var item CartItem
		var variantAvail, productAvail, categoryActive, parentActive int
		if err := rows.Scan(&item.ID, &item.Quantity, &item.Preparation,
			&item.VariantID, &item.VariantName, &item.UnitPrice, &variantAvail,
			&item.ProductID, &item.ProductName, &item.ImageURL, &productAvail,
			&categoryActive, &parentActive); err != nil {
			return cart, err
		}
		item.Available = variantAvail == 1 && productAvail == 1 && categoryActive == 1 && parentActive == 1
		item.LineTotal = item.UnitPrice * int64(item.Quantity)
		if item.Available {
			cart.Total += item.LineTotal
			cart.Count += item.Quantity
		}
		cart.Items = append(cart.Items, item)
	}
	return cart, rows.Err()
}

func (a *App) handleCreateCart(w http.ResponseWriter, r *http.Request) {
	token := cartTokenFromRequest(r)
	if id, err := a.findCart(r.Context(), token); err == nil {
		cart, err := a.loadCart(r.Context(), id)
		if err != nil {
			fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
			return
		}
		cart.Token = token
		writeJSON(w, http.StatusOK, cart)
		return
	}
	_, token, err := a.createCart(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось создать корзину")
		return
	}
	writeJSON(w, http.StatusCreated, Cart{Token: token, Items: []CartItem{}})
}

func (a *App) handleGetCart(w http.ResponseWriter, r *http.Request) {
	token := cartTokenFromRequest(r)
	id, err := a.findCart(r.Context(), token)
	if err != nil {
		writeJSON(w, http.StatusOK, Cart{Items: []CartItem{}})
		return
	}
	cart, err := a.loadCart(r.Context(), id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
		return
	}
	cart.Token = token
	writeJSON(w, http.StatusOK, cart)
}

func (a *App) availableVariant(ctx context.Context, variantID int64) (productID int64, prepOptions map[string]bool, err error) {
	var pAvailable, vAvailable, categoryActive, parentActive int
	err = a.db.QueryRowContext(ctx, `
		SELECT v.product_id, v.available, p.available, COALESCE(c.active, 0), COALESCE(pc.active, 1)
		FROM product_variants v
		JOIN products p ON p.id=v.product_id
		LEFT JOIN categories c ON c.id=p.category_id
		LEFT JOIN categories pc ON pc.id=c.parent_id
		WHERE v.id=?`, variantID).Scan(&productID, &vAvailable, &pAvailable, &categoryActive, &parentActive)
	if err != nil {
		return 0, nil, err
	}
	if vAvailable != 1 || pAvailable != 1 || categoryActive != 1 || parentActive != 1 {
		return 0, nil, errors.New("товар недоступен")
	}
	prepOptions = map[string]bool{}
	rows, err := a.db.QueryContext(ctx, `SELECT name FROM product_preparations WHERE product_id=? AND active=1`, productID)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			prepOptions[name] = true
		}
	}
	return productID, prepOptions, rows.Err()
}

func (a *App) handleAddCartItem(w http.ResponseWriter, r *http.Request) {
	var in CartItemInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Quantity <= 0 {
		in.Quantity = 1
	}
	in.Quantity = clampInt(in.Quantity, 1, 99)
	in.Preparation = trimLen(in.Preparation, 120)
	if in.VariantID <= 0 {
		fail(w, http.StatusBadRequest, "выберите вариант товара")
		return
	}
	_, prepOptions, err := a.availableVariant(r.Context(), in.VariantID)
	if err != nil {
		fail(w, http.StatusBadRequest, "товар недоступен для заказа")
		return
	}
	if in.Preparation != "" && !prepOptions[in.Preparation] {
		fail(w, http.StatusBadRequest, "недопустимый способ приготовления")
		return
	}
	cartID, token, err := a.ensureCart(r.Context(), cartTokenFromRequest(r))
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось создать корзину")
		return
	}
	_, err = a.db.ExecContext(r.Context(), `
		INSERT INTO cart_items(cart_id, variant_id, preparation, quantity)
		VALUES(?,?,?,?)
		ON CONFLICT(cart_id, variant_id, preparation)
		DO UPDATE SET quantity = MIN(99, cart_items.quantity + excluded.quantity)`,
		cartID, in.VariantID, in.Preparation, in.Quantity)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось добавить товар в корзину")
		return
	}
	_ = a.touchCart(r.Context(), cartID)
	cart, err := a.loadCart(r.Context(), cartID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
		return
	}
	cart.Token = token
	writeJSON(w, http.StatusOK, cart)
}

func (a *App) touchCart(ctx context.Context, cartID int64) error {
	_, err := a.db.ExecContext(ctx, `UPDATE carts SET updated_at=? WHERE id=?`, nowString(), cartID)
	return err
}

func (a *App) handleUpdateCartItem(w http.ResponseWriter, r *http.Request) {
	itemID, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var in struct {
		Quantity int `json:"quantity"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	token := cartTokenFromRequest(r)
	cartID, err := a.findCart(r.Context(), token)
	if err != nil {
		fail(w, http.StatusNotFound, "корзина не найдена")
		return
	}
	var owner int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT cart_id FROM cart_items WHERE id=?`, itemID).Scan(&owner); err != nil || owner != cartID {
		fail(w, http.StatusNotFound, "позиция не найдена")
		return
	}
	if in.Quantity <= 0 {
		_, err = a.db.ExecContext(r.Context(), `DELETE FROM cart_items WHERE id=?`, itemID)
	} else {
		in.Quantity = clampInt(in.Quantity, 1, 99)
		_, err = a.db.ExecContext(r.Context(), `UPDATE cart_items SET quantity=? WHERE id=?`, in.Quantity, itemID)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось обновить корзину")
		return
	}
	cart, err := a.loadCart(r.Context(), cartID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
		return
	}
	cart.Token = token
	writeJSON(w, http.StatusOK, cart)
}

func (a *App) handleDeleteCartItem(w http.ResponseWriter, r *http.Request) {
	itemID, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	token := cartTokenFromRequest(r)
	cartID, err := a.findCart(r.Context(), token)
	if err != nil {
		fail(w, http.StatusNotFound, "корзина не найдена")
		return
	}
	var owner int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT cart_id FROM cart_items WHERE id=?`, itemID).Scan(&owner); err != nil || owner != cartID {
		fail(w, http.StatusNotFound, "позиция не найдена")
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM cart_items WHERE id=?`, itemID); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось удалить позицию")
		return
	}
	cart, err := a.loadCart(r.Context(), cartID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
		return
	}
	cart.Token = token
	writeJSON(w, http.StatusOK, cart)
}
