package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

func validateCustomer(in *CreateOrderInput) error {
	in.CustomerName = trimLen(in.CustomerName, 80)
	in.Phone = trimLen(in.Phone, 30)
	in.Address = trimLen(in.Address, 300)
	in.Comment = trimLen(in.Comment, 600)
	if len([]rune(in.CustomerName)) < 2 {
		return errors.New("укажите имя")
	}
	digits := 0
	for _, r := range in.Phone {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if digits < 10 {
		return errors.New("укажите корректный телефон")
	}
	switch in.Fulfillment {
	case "", "delivery":
		in.Fulfillment = "delivery"
	case "pickup":
	default:
		return errors.New("некорректный способ получения")
	}
	if in.Fulfillment == "delivery" && in.Address == "" {
		return errors.New("укажите адрес доставки")
	}
	switch in.PaymentMethod {
	case "", "on_delivery":
		in.PaymentMethod = "on_delivery"
	case "online":
	default:
		return errors.New("некорректный способ оплаты")
	}
	return nil
}

func (a *App) buildLinesFromInput(ctx context.Context, items []OrderItemInput) ([]OrderLine, error) {
	if len(items) == 0 {
		return nil, errors.New("добавьте блюда в заказ")
	}
	if len(items) > 60 {
		return nil, errors.New("слишком много позиций в заказе")
	}
	lines := make([]OrderLine, 0, len(items))
	for _, item := range items {
		if item.VariantID <= 0 {
			return nil, errors.New("некорректная позиция заказа")
		}
		qty := clampInt(item.Quantity, 1, 99)
		prep := trimLen(item.Preparation, 120)
		var productID, variantID int64
		var productName, image, variantName string
		var price int64
		var variantAvail, productAvail int
		err := a.db.QueryRowContext(ctx, `
			SELECT p.id, p.name, p.image_url, v.id, v.name, v.price, v.available, p.available
			FROM product_variants v
			JOIN products p ON p.id=v.product_id
			LEFT JOIN categories c ON c.id=p.category_id
			LEFT JOIN categories pc ON pc.id=c.parent_id
			WHERE v.id=? AND c.active=1 AND (pc.id IS NULL OR pc.active=1)`, item.VariantID).Scan(&productID, &productName, &image, &variantID, &variantName, &price, &variantAvail, &productAvail)
		if err != nil {
			return nil, fmt.Errorf("позиция меню не найдена")
		}
		if variantAvail != 1 || productAvail != 1 {
			return nil, fmt.Errorf("товар «%s» недоступен", productName)
		}
		if prep != "" {
			var prepCount int
			_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM product_preparations WHERE product_id=? AND name=? AND active=1`, productID, prep).Scan(&prepCount)
			if prepCount == 0 {
				return nil, fmt.Errorf("недопустимый способ приготовления для «%s»", productName)
			}
		}
		lines = append(lines, OrderLine{
			ProductID:   productID,
			VariantID:   variantID,
			Name:        productName,
			VariantName: variantName,
			Preparation: prep,
			Quantity:    qty,
			UnitPrice:   price,
			LineTotal:   price * int64(qty),
		})
	}
	return lines, nil
}

func (a *App) createOrder(ctx context.Context, in CreateOrderInput, lines []OrderLine, cartID int64, changedBy, source string) (int64, string, int64, error) {
	if err := validateCustomer(&in); err != nil {
		return 0, "", 0, err
	}
	if len(lines) == 0 {
		return 0, "", 0, errors.New("заказ пуст")
	}
	if source != OrderSourceWebsite {
		source = OrderSourceAdmin
	}
	var total int64
	for _, l := range lines {
		total += l.LineTotal
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", 0, err
	}
	defer tx.Rollback()

	var orderID int64
	var code string
	for attempt := 0; attempt < 6; attempt++ {
		code, err = randomPublicCode()
		if err != nil {
			return 0, "", 0, err
		}
		res, e := tx.ExecContext(ctx, `INSERT INTO orders(public_code,customer_name,phone,fulfillment,address,comment,payment_method,payment_status,status,total,source)
			VALUES(?,?,?,?,?,?,?,'unpaid',?,?,?)`,
			code, in.CustomerName, in.Phone, in.Fulfillment, in.Address, in.Comment, in.PaymentMethod, StatusPendingConfirmation, total, source)
		if e == nil {
			orderID, _ = res.LastInsertId()
			break
		}
		if !strings.Contains(strings.ToLower(e.Error()), "unique") {
			return 0, "", 0, e
		}
	}
	if orderID == 0 {
		return 0, "", 0, errors.New("не удалось создать номер заказа")
	}
	for _, l := range lines {
		if _, err = tx.ExecContext(ctx, `INSERT INTO order_items(order_id,product_id,variant_id,product_name,variant_name,preparation,quantity,unit_price,line_total)
			VALUES(?,?,?,?,?,?,?,?,?)`,
			orderID, l.ProductID, l.VariantID, l.Name, l.VariantName, l.Preparation, l.Quantity, l.UnitPrice, l.LineTotal); err != nil {
			return 0, "", 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO order_status_history(order_id,old_status,new_status,changed_by) VALUES(?,?,?,?)`,
		orderID, "", StatusPendingConfirmation, changedBy); err != nil {
		return 0, "", 0, err
	}
	if in.PaymentMethod == "online" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO payments(order_id,provider,status,amount) VALUES(?,'','pending',?)`, orderID, total); err != nil {
			return 0, "", 0, err
		}
	}
	if cartID > 0 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id=?`, cartID); err != nil {
			return 0, "", 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, "", 0, err
	}
	return orderID, code, total, nil
}

func scanOrder(row interface{ Scan(...any) error }) (Order, error) {
	var o Order
	err := row.Scan(&o.ID, &o.PublicCode, &o.CustomerName, &o.Phone, &o.Fulfillment,
		&o.Address, &o.Comment, &o.PaymentMethod, &o.PaymentStatus, &o.Status,
		&o.Total, &o.Source, &o.CreatedAt, &o.UpdatedAt)
	if o.Source == "" {
		o.Source = OrderSourceAdmin
	}
	o.Items = []OrderLine{}
	return o, err
}

const orderSelect = `SELECT id, public_code, customer_name, phone, fulfillment, address, comment,
	payment_method, payment_status, status, total, COALESCE(source,'admin'), created_at, updated_at FROM orders`

func (a *App) loadOrderItems(ctx context.Context, orderID int64) ([]OrderLine, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT product_id, variant_id, product_name, variant_name, preparation, quantity, unit_price, line_total
		FROM order_items WHERE order_id=? ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]OrderLine, 0, 8)
	for rows.Next() {
		var l OrderLine
		if err := rows.Scan(&l.ProductID, &l.VariantID, &l.Name, &l.VariantName, &l.Preparation, &l.Quantity, &l.UnitPrice, &l.LineTotal); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return items, rows.Err()
}

func (a *App) loadOrderHistory(ctx context.Context, orderID int64) ([]OrderStatusHistory, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT old_status, new_status, changed_by, created_at FROM order_status_history WHERE order_id=? ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make([]OrderStatusHistory, 0, 6)
	for rows.Next() {
		var h OrderStatusHistory
		if err := rows.Scan(&h.OldStatus, &h.NewStatus, &h.ChangedBy, &h.CreatedAt); err != nil {
			return nil, err
		}
		history = append(history, h)
	}
	return history, rows.Err()
}

// ---------- Admin orders ----------

func (a *App) handleAdminOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []any{}
	if st := strings.TrimSpace(q.Get("status")); st != "" && st != "all" {
		where = append(where, "status=?")
		args = append(args, st)
	}
	if search := strings.TrimSpace(q.Get("q")); search != "" {
		where = append(where, "(public_code LIKE ? OR customer_name LIKE ? OR phone LIKE ?)")
		like := "%" + search + "%"
		args = append(args, like, like, like)
	}
	limit := clampInt(atoiDefault(q.Get("limit"), 100), 1, 500)
	offset := atoiDefault(q.Get("offset"), 0)
	if offset < 0 {
		offset = 0
	}
	query := orderSelect + " WHERE " + strings.Join(where, " AND ") + " ORDER BY id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := a.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить заказы")
		return
	}
	defer rows.Close()
	orders := make([]Order, 0, 32)
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			fail(w, http.StatusInternalServerError, "не удалось загрузить заказы")
			return
		}
		orders = append(orders, o)
	}
	writeJSON(w, http.StatusOK, orders)
}

func (a *App) handleAdminOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	o, err := scanOrder(a.db.QueryRowContext(r.Context(), orderSelect+` WHERE id=?`, id))
	if err != nil {
		fail(w, http.StatusNotFound, "заказ не найден")
		return
	}
	items, _ := a.loadOrderItems(r.Context(), id)
	history, _ := a.loadOrderHistory(r.Context(), id)
	o.Items = items
	writeJSON(w, http.StatusOK, map[string]any{"order": o, "history": history})
}

func (a *App) handleAdminCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in CreateOrderInput
	if !decodeJSON(w, r, &in) {
		return
	}
	lines, err := a.buildLinesFromInput(r.Context(), in.Items)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	user, _ := currentUser(r)
	id, code, total, err := a.createOrder(r.Context(), in, lines, 0, user.Username, OrderSourceAdmin)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "public_code": code, "total": total})
}

// handlePublicCreateOrder turns the server-side cart into an order that lands
// in the admin panel. Prices and availability are resolved from the database,
// never from the client payload.
func (a *App) handlePublicCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in CreateOrderInput
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	cartID, err := a.findCart(ctx, cartTokenFromRequest(r))
	if err != nil {
		fail(w, http.StatusBadRequest, "корзина пуста")
		return
	}
	rows, err := a.db.QueryContext(ctx, `SELECT variant_id, quantity, preparation FROM cart_items WHERE cart_id=? ORDER BY id`, cartID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
		return
	}
	items := make([]OrderItemInput, 0, 8)
	for rows.Next() {
		var item OrderItemInput
		if err := rows.Scan(&item.VariantID, &item.Quantity, &item.Preparation); err != nil {
			rows.Close()
			fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		fail(w, http.StatusInternalServerError, "не удалось загрузить корзину")
		return
	}
	rows.Close()
	if len(items) == 0 {
		fail(w, http.StatusBadRequest, "корзина пуста")
		return
	}
	lines, err := a.buildLinesFromInput(ctx, items)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if len([]rune(strings.TrimSpace(in.CustomerName))) < 2 {
		in.CustomerName = "Клиент сайта"
	}
	if strings.TrimSpace(in.PaymentMethod) == "" {
		in.PaymentMethod = "on_delivery"
	}
	_, code, total, err := a.createOrder(ctx, in, lines, cartID, "website", OrderSourceWebsite)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"public_code": code,
		"total":       total,
		"status":      StatusPendingConfirmation,
	})
}

func (a *App) handleUpdateOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var in struct {
		Status        string `json:"status"`
		PaymentStatus string `json:"payment_status"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if !allowedOrderStatuses[in.Status] {
		fail(w, http.StatusBadRequest, "недопустимый статус заказа")
		return
	}
	var oldStatus, paymentStatus, paymentMethod string
	if err = a.db.QueryRowContext(r.Context(), `SELECT status, payment_status, payment_method FROM orders WHERE id=?`, id).
		Scan(&oldStatus, &paymentStatus, &paymentMethod); err != nil {
		fail(w, http.StatusNotFound, "заказ не найден")
		return
	}
	if in.PaymentStatus != "" && in.PaymentStatus != "paid" && in.PaymentStatus != "unpaid" && in.PaymentStatus != "refunded" {
		fail(w, http.StatusBadRequest, "недопустимый статус оплаты")
		return
	}
	if in.PaymentStatus == "" {
		in.PaymentStatus = paymentStatus
	}
	if in.Status == StatusCompleted && paymentMethod == "on_delivery" && in.PaymentStatus == "unpaid" {
		in.PaymentStatus = "paid"
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось начать транзакцию")
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(r.Context(), `UPDATE orders SET status=?, payment_status=?, updated_at=? WHERE id=?`,
		in.Status, in.PaymentStatus, nowString(), id); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось обновить заказ")
		return
	}
	if oldStatus != in.Status {
		user, _ := currentUser(r)
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO order_status_history(order_id,old_status,new_status,changed_by) VALUES(?,?,?,?)`,
			id, oldStatus, in.Status, user.Username); err != nil {
			fail(w, http.StatusInternalServerError, "не удалось сохранить историю")
			return
		}
		if in.Status == StatusCompleted {
			_, _ = tx.ExecContext(r.Context(), `UPDATE payments SET status='paid' WHERE order_id=? AND status='pending'`, id)
		}
	}
	if err = tx.Commit(); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось обновить заказ")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleDeleteOrder permanently removes an order together with its items,
// status history and payment records. Administrators only.
func (a *App) handleDeleteOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось начать транзакцию")
		return
	}
	defer tx.Rollback()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM orders WHERE id=?`, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "заказ не найден")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось удалить заказ")
		return
	}
	for _, table := range []string{"payments", "order_status_history", "order_items"} {
		if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE order_id=?`, id); err != nil {
			fail(w, http.StatusInternalServerError, "не удалось удалить заказ")
			return
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM orders WHERE id=?`, id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось удалить заказ")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "заказ не найден")
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось удалить заказ")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (a *App) handleOrderHistory(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	history, err := a.loadOrderHistory(r.Context(), id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить историю")
		return
	}
	writeJSON(w, http.StatusOK, history)
}
