package main

import (
	"context"
	"crypto/subtle"
	"net/http"
)

func (a *App) staffCount(ctx context.Context) (int, error) {
	var count int
	err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff_users`).Scan(&count)
	return count, err
}

func (a *App) handleSetupPage(w http.ResponseWriter, r *http.Request) {
	count, err := a.staffCount(r.Context())
	if err != nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	if count > 0 {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	a.serveEmbeddedHTML(w, "setup.html")
}

func (a *App) handleSetup(w http.ResponseWriter, r *http.Request) {
	count, err := a.staffCount(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось проверить состояние системы")
		return
	}
	if count > 0 {
		fail(w, http.StatusConflict, "система уже настроена")
		return
	}

	var in SetupInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if a.setupToken == "" || subtle.ConstantTimeCompare([]byte(in.Token), []byte(a.setupToken)) != 1 {
		fail(w, http.StatusForbidden, "неверный токен настройки. откройте ссылку из логов сервера")
		return
	}
	username, err := normalizeUsername(in.Username)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	displayName := trimLen(in.DisplayName, 80)
	if displayName == "" {
		displayName = "Администратор"
	}

	// Повторная проверка внутри INSERT защищает от одновременных запросов.
	res, err := a.db.ExecContext(r.Context(), `INSERT INTO staff_users(username,display_name,password_hash,role,active)
		SELECT ?,?,?,'admin',1 WHERE NOT EXISTS (SELECT 1 FROM staff_users)`, username, displayName, hash)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось создать администратора")
		return
	}
	created, _ := res.RowsAffected()
	if created == 0 {
		fail(w, http.StatusConflict, "система уже настроена")
		return
	}

	a.setSessionCookie(w, username, "admin")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "username": username})
}
