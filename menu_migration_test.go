package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrateMenuV2RebuildsFoodAndKeepsBarAndOrders(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}

	// Old-style food catalog + bar catalog.
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	mustExec(`INSERT INTO categories(id,parent_id,name,slug,sort_order,active) VALUES
		(1,NULL,'Раки','raki',10,1),
		(2,1,'Готовые раки','gotovye-raki',2,1),
		(16,NULL,'Бар','bar',40,1),
		(17,16,'Пиво разливное','pivo-razlivnoe',1,1)`)
	mustExec(`INSERT INTO products(id,category_id,name,image_url,available,featured) VALUES
		(1,2,'Раки готовые','/img/feature-crayfish.jpg',1,1),
		(38,17,'Айингер Лагер Хелль','',1,0)`)
	mustExec(`INSERT INTO product_variants(id,product_id,name,weight,price) VALUES (1,1,'1 кг','1 кг',600000)`)
	mustExec(`INSERT INTO orders(id,public_code,customer_name,phone,fulfillment,payment_method,total) VALUES (1,'RP-OLD','Иван','+7 900 000-00-00','pickup','on_delivery',600000)`)
	mustExec(`INSERT INTO order_items(order_id,product_id,variant_id,product_name,variant_name,quantity,unit_price,line_total) VALUES (1,1,1,'Раки готовые','1 кг',1,600000,600000)`)
	mustExec(`INSERT INTO settings(key,value) VALUES ('seeded','1')`)

	if err = migrateMenuV2(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err = migrateMenuV2(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if err = applyProductImages(db); err != nil {
		t.Fatalf("apply images: %v", err)
	}

	var foodCount, barCount, orders, orderItems int
	_ = db.QueryRow(`SELECT COUNT(*) FROM products p JOIN categories c ON c.id=p.category_id WHERE c.slug NOT IN ('bar','pivo-razlivnoe')`).Scan(&foodCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM products WHERE id=38 AND image_url='/img/products/p38.jpg'`).Scan(&barCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM orders WHERE public_code='RP-OLD'`).Scan(&orders)
	_ = db.QueryRow(`SELECT COUNT(*) FROM order_items WHERE order_id=1 AND product_name='Раки готовые'`).Scan(&orderItems)
	if foodCount != 46 {
		t.Fatalf("food products = %d, want 46", foodCount)
	}
	if barCount != 1 {
		t.Fatalf("bar product was not preserved / photo not assigned")
	}
	if orders != 1 || orderItems != 1 {
		t.Fatalf("orders=%d order_items=%d, want 1/1", orders, orderItems)
	}
	var oldCat int
	_ = db.QueryRow(`SELECT COUNT(*) FROM categories WHERE slug='gotovye-raki'`).Scan(&oldCat)
	if oldCat != 0 {
		t.Fatalf("old category gotovye-raki still exists")
	}
	var menuApplied string
	_ = db.QueryRow(`SELECT value FROM settings WHERE key='menu_v2'`).Scan(&menuApplied)
	if menuApplied != "1" {
		t.Fatalf("menu_v2 = %q", menuApplied)
	}
}
