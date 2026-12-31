package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestDeleteOrderAdminOnlyAndRemovesRelatedRows(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "orders.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{db: db, sessionSecret: []byte("01234567890123456789012345678901")}
	if _, err = db.Exec(`INSERT INTO staff_users(username,display_name,password_hash,role,active)
		VALUES ('admin','Admin','x','admin',1),('manager','Manager','x','manager',1)`); err != nil {
		t.Fatal(err)
	}
	insertOrder := func(code string) int64 {
		res, err := db.Exec(`INSERT INTO orders(public_code,customer_name,phone,fulfillment,address,comment,payment_method,payment_status,status,total,source)
			VALUES (?,'Иван','+7 900 000-00-00','delivery','Москва','','online','unpaid','pending_confirmation',150000,'website')`, code)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err = db.Exec(`INSERT INTO order_items(order_id,product_id,variant_id,product_name,variant_name,quantity,unit_price,line_total)
			VALUES (?,0,0,'Раки','1 кг',1,150000,150000)`, id); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO order_status_history(order_id,old_status,new_status,changed_by)
			VALUES (?,'','pending_confirmation','website')`, id); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO payments(order_id,provider,status,amount) VALUES (?,'','pending',150000)`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	orderID := insertOrder("RP-DELETE")
	keepID := insertOrder("RP-KEEP")

	mux := app.routes()
	callDelete := func(path, username, role string) int {
		req := httptest.NewRequest(http.MethodDelete, path, nil)
		req.AddCookie(&http.Cookie{
			Name:  sessionCookieName,
			Value: app.makeSession(username, role, time.Now().Add(time.Hour)),
		})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := callDelete(fmt.Sprintf("/api/v1/admin/orders/%d", orderID), "manager", "manager"); code != http.StatusForbidden {
		t.Fatalf("manager delete status = %d, want 403", code)
	}
	if count := countRows(t, db, "orders", "id=?", orderID); count != 1 {
		t.Fatalf("order removed by manager")
	}

	if code := callDelete(fmt.Sprintf("/api/v1/admin/orders/%d", orderID), "admin", "admin"); code != http.StatusOK {
		t.Fatalf("admin delete status = %d, want 200", code)
	}
	for _, check := range []struct {
		table string
		where string
	}{
		{"orders", "id=?"},
		{"order_items", "order_id=?"},
		{"order_status_history", "order_id=?"},
		{"payments", "order_id=?"},
	} {
		if count := countRows(t, db, check.table, check.where, orderID); count != 0 {
			t.Fatalf("%s rows left after delete: %d", check.table, count)
		}
	}
	if count := countRows(t, db, "orders", "id=?", keepID); count != 1 {
		t.Fatalf("other order was removed")
	}
	for _, table := range []string{"order_items", "order_status_history", "payments"} {
		if count := countRows(t, db, table, "order_id=?", keepID); count != 1 {
			t.Fatalf("%s rows for other order = %d, want 1", table, count)
		}
	}

	if code := callDelete(fmt.Sprintf("/api/v1/admin/orders/%d", orderID), "admin", "admin"); code != http.StatusNotFound {
		t.Fatalf("repeat delete status = %d, want 404", code)
	}
	if code := callDelete("/api/v1/admin/orders/abc", "admin", "admin"); code != http.StatusBadRequest {
		t.Fatalf("invalid id delete status = %d, want 400", code)
	}
}

func countRows(t *testing.T, db *sql.DB, table, where string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s", table, where), args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
