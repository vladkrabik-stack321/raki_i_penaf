package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *App) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var stats dashboardStats
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products`).Scan(&stats.ProductsTotal)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE available=1`).Scan(&stats.ProductsAvailable)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories`).Scan(&stats.CategoriesTotal)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders`).Scan(&stats.OrdersTotal)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE status IN ('pending_confirmation','awaiting_payment')`).Scan(&stats.OrdersNew)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE date(created_at)=date('now')`).Scan(&stats.OrdersToday)
	_ = a.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(total),0) FROM orders WHERE status='completed'`).Scan(&stats.CompletedRevenue)
	_ = a.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(total),0) FROM orders WHERE status='completed' AND date(created_at)=date('now')`).Scan(&stats.RevenueToday)
	_ = a.db.QueryRowContext(ctx, `SELECT COALESCE(CAST(AVG(total) AS INTEGER),0) FROM orders WHERE status <> 'cancelled'`).Scan(&stats.AverageOrder)

	recent := make([]Order, 0, 32)
	rows, err := a.db.QueryContext(ctx, orderSelect+` WHERE created_at >= datetime('now','-1 month') ORDER BY id DESC`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			o, e := scanOrder(rows)
			if e != nil {
				break
			}
			recent = append(recent, o)
		}
	}

	type topProduct struct {
		Name     string `json:"name"`
		Quantity int    `json:"quantity"`
		Revenue  int64  `json:"revenue"`
	}
	// Спрос: все позиции, отсортированные по количеству заказанных единиц.
	top := make([]topProduct, 0, 16)
	rows2, err := a.db.QueryContext(ctx, `SELECT oi.product_name, SUM(oi.quantity), SUM(oi.line_total)
		FROM order_items oi JOIN orders o ON o.id=oi.order_id
		WHERE o.status <> 'cancelled'
		GROUP BY oi.product_name ORDER BY SUM(oi.quantity) DESC, oi.product_name`)
	if err == nil {
		defer rows2.Close()
		for rows2.Next() {
			var p topProduct
			if rows2.Scan(&p.Name, &p.Quantity, &p.Revenue) == nil {
				top = append(top, p)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stats":         stats,
		"recent_orders": recent,
		"top_products":  top,
	})
}

// ---------- Staff ----------

func (a *App) handleListStaff(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, username, display_name, role, active, created_at FROM staff_users ORDER BY id`)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить сотрудников")
		return
	}
	defer rows.Close()
	staff := make([]StaffUser, 0, 8)
	for rows.Next() {
		var u StaffUser
		var active int
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &active, &u.CreatedAt); err != nil {
			fail(w, http.StatusInternalServerError, "не удалось загрузить сотрудников")
			return
		}
		u.Active = active == 1
		staff = append(staff, u)
	}
	writeJSON(w, http.StatusOK, staff)
}

func validRole(role string) bool {
	return role == "admin" || role == "manager"
}

func (a *App) handleCreateStaff(w http.ResponseWriter, r *http.Request) {
	var in StaffInput
	if !decodeJSON(w, r, &in) {
		return
	}
	username, err := normalizeUsername(in.Username)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	in.DisplayName = trimLen(in.DisplayName, 80)
	if in.DisplayName == "" {
		in.DisplayName = username
	}
	if in.Role == "" {
		in.Role = "manager"
	}
	if !validRole(in.Role) {
		fail(w, http.StatusBadRequest, "некорректная роль")
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := a.db.ExecContext(r.Context(), `INSERT INTO staff_users(username,display_name,password_hash,role,active)
		VALUES(?,?,?,?,1)`, username, in.DisplayName, hash, in.Role)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			fail(w, http.StatusConflict, "сотрудник с таким логином уже существует")
			return
		}
		fail(w, http.StatusInternalServerError, "не удалось создать сотрудника")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (a *App) handleUpdateStaff(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusBadRequest, "некорректный идентификатор")
		return
	}
	var in StaffPatch
	if !decodeJSON(w, r, &in) {
		return
	}
	var newPasswordHash string
	if in.Password != "" {
		hash, hashErr := hashPassword(in.Password)
		if hashErr != nil {
			fail(w, http.StatusBadRequest, hashErr.Error())
			return
		}
		newPasswordHash = hash
	}
	current, _ := currentUser(r)
	var username, role string
	var active int
	if err = a.db.QueryRowContext(r.Context(), `SELECT username, role, active FROM staff_users WHERE id=?`, id).
		Scan(&username, &role, &active); err != nil {
		fail(w, http.StatusNotFound, "сотрудник не найден")
		return
	}
	newRole := role
	if in.Role != "" {
		if !validRole(in.Role) {
			fail(w, http.StatusBadRequest, "некорректная роль")
			return
		}
		newRole = in.Role
	}
	newActive := active == 1
	if in.Active != nil {
		newActive = *in.Active
	}
	if username == current.Username && !newActive {
		fail(w, http.StatusBadRequest, "нельзя отключить собственную учётную запись")
		return
	}
	if role == "admin" && (newRole != "admin" || !newActive) {
		var admins int
		_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM staff_users WHERE role='admin' AND active=1`).Scan(&admins)
		if admins <= 1 {
			fail(w, http.StatusBadRequest, "в системе должен остаться хотя бы один активный администратор")
			return
		}
	}
	displayName := ""
	if in.DisplayName != nil {
		displayName = trimLen(*in.DisplayName, 80)
	}
	if displayName != "" {
		if _, err = a.db.ExecContext(r.Context(), `UPDATE staff_users SET display_name=? WHERE id=?`, displayName, id); err != nil {
			fail(w, http.StatusInternalServerError, "не удалось сохранить сотрудника")
			return
		}
	}
	if newPasswordHash != "" {
		if _, err = a.db.ExecContext(r.Context(), `UPDATE staff_users SET password_hash=? WHERE id=?`, newPasswordHash, id); err != nil {
			fail(w, http.StatusInternalServerError, "не удалось сменить пароль")
			return
		}
	}
	if _, err = a.db.ExecContext(r.Context(), `UPDATE staff_users SET role=?, active=? WHERE id=?`, newRole, boolToInt(newActive), id); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить сотрудника")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- Settings ----------

func (a *App) handleAdminSettings(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings(r.Context(), a.db)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить настройки")
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (a *App) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var in SettingsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.SiteName = trimLen(in.SiteName, 80)
	in.Phone = trimLen(in.Phone, 40)
	in.Email = trimLen(in.Email, 120)
	in.Address = trimLen(in.Address, 240)
	in.Hours = trimLen(in.Hours, 120)
	in.DeliveryNote = trimLen(in.DeliveryNote, 600)
	in.VK = trimLen(in.VK, 200)
	if in.SiteName == "" {
		fail(w, http.StatusBadRequest, "укажите название сайта")
		return
	}
	if err := saveSettings(r.Context(), a.db, in); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить настройки")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- Uploads ----------

var allowedUploadExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".svg": true,
}

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 9<<20)
	if err := r.ParseMultipartForm(9 << 20); err != nil {
		fail(w, http.StatusBadRequest, "файл слишком большой (максимум 8 МБ)")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, "выберите файл")
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !allowedUploadExt[ext] {
		fail(w, http.StatusBadRequest, "допустимы изображения JPG, PNG, WEBP, GIF или SVG")
		return
	}
	name, err := randomHex(12)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить файл")
		return
	}
	safeName := name + ext
	dst, err := os.Create(filepath.Join(a.uploadsDir, safeName))
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось сохранить файл")
		return
	}
	defer dst.Close()
	if _, err = io.Copy(dst, file); err != nil {
		_ = os.Remove(filepath.Join(a.uploadsDir, safeName))
		fail(w, http.StatusInternalServerError, "не удалось сохранить файл")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": "/uploads/" + safeName})
}

// ---------- Backup ----------

func (a *App) handleBackup(w http.ResponseWriter, r *http.Request) {
	if err := os.MkdirAll(a.backupDir, 0755); err != nil {
		fail(w, http.StatusInternalServerError, "не удалось создать папку резервных копий")
		return
	}
	name := "raki-backup-" + time.Now().UTC().Format("20060102-150405") + ".db"
	path := filepath.Join(a.backupDir, name)
	quoted := strings.ReplaceAll(path, "'", "''")
	if _, err := a.db.ExecContext(r.Context(), `VACUUM INTO '`+quoted+`'`); err != nil {
		// Fallback for builds without VACUUM INTO support.
		_ = os.Remove(path)
		if err2 := copyFile(a.dbPath, path); err2 != nil {
			fail(w, http.StatusInternalServerError, "не удалось создать резервную копию")
			return
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, path)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
