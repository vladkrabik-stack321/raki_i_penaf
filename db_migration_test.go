package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrateStaffRolesRewritesOperator(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE staff_users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL UNIQUE,
		display_name TEXT NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL CHECK(role IN ('admin','manager','operator')),
		active INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO staff_users(username,display_name,password_hash,role)
		VALUES ('oldop','Old Operator','x','operator'),('boss','Boss','y','admin')`); err != nil {
		t.Fatal(err)
	}

	if err = migrateStaffRoles(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err = migrateStaffRoles(db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	rows, err := db.Query(`SELECT username,role FROM staff_users ORDER BY username`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	roles := map[string]string{}
	for rows.Next() {
		var username, role string
		if err = rows.Scan(&username, &role); err != nil {
			t.Fatal(err)
		}
		roles[username] = role
	}
	if roles["oldop"] != "manager" {
		t.Fatalf("operator role = %q, want manager", roles["oldop"])
	}
	if roles["boss"] != "admin" {
		t.Fatalf("admin role = %q, want admin", roles["boss"])
	}

	if _, err = db.Exec(`INSERT INTO staff_users(username,display_name,password_hash,role)
		VALUES ('bad','Bad','z','operator')`); err == nil {
		t.Fatal("operator role was accepted by the new CHECK constraint")
	}
}
