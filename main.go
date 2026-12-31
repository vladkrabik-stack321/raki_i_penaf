package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/base64"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed web
var webAssets embed.FS

type Config struct {
	Addr          string
	DBPath        string
	UploadsDir    string
	BackupDir     string
	SeedFile      string
	SiteURL       string
	SessionSecret string
	SecureCookie  bool
	TrustProxy    bool
}

type App struct {
	db            *sql.DB
	cfg           Config
	sessionSecret []byte
	secureCookie  bool
	trustProxy    bool
	uploadsDir    string
	backupDir     string
	dbPath        string
	siteURL       string
	setupToken    string
	limiter       *loginLimiter
}

func loadConfig() Config {
	secret := os.Getenv("SESSION_SECRET")
	if len(secret) < 32 {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			log.Fatal("cannot generate session secret: ", err)
		}
		secret = base64.RawURLEncoding.EncodeToString(buf)
		log.Println("WARNING: SESSION_SECRET is not set or shorter than 32 characters. Generated an ephemeral secret; all admin sessions will be reset on restart.")
	}
	siteURL := strings.TrimRight(os.Getenv("SITE_URL"), "/")
	if siteURL == "" {
		siteURL = "http://localhost:8080"
	}
	return Config{
		Addr:          envOr("ADDR", ":8080"),
		DBPath:        envOr("DB_PATH", "./data/raki.db"),
		UploadsDir:    envOr("UPLOADS_DIR", "./uploads"),
		BackupDir:     envOr("BACKUP_DIR", "./backups"),
		SeedFile:      envOr("SEED_FILE", "./data/menu_seed.json"),
		SiteURL:       siteURL,
		SessionSecret: secret,
		SecureCookie:  strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true"),
		TrustProxy:    strings.EqualFold(os.Getenv("TRUST_PROXY"), "true"),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	cfg := loadConfig()
	db, err := openDB(cfg.DBPath)
	if err != nil {
		log.Fatal("database: ", err)
	}
	defer db.Close()

	if err = seedIfNeeded(db, cfg.SeedFile); err != nil {
		log.Fatal("seed: ", err)
	}
	if err = ensureSettings(db); err != nil {
		log.Fatal("settings: ", err)
	}
	var staffCount int
	if err = db.QueryRow(`SELECT COUNT(*) FROM staff_users`).Scan(&staffCount); err != nil {
		log.Fatal("staff: ", err)
	}
	var setupToken string
	if staffCount == 0 {
		setupToken, err = randomHex(16)
		if err != nil {
			log.Fatal("setup token: ", err)
		}
		log.Printf("first run: open %s/setup#token=%s to create an administrator", cfg.SiteURL, setupToken)
	}
	for _, dir := range []string{cfg.UploadsDir, cfg.BackupDir} {
		if err = os.MkdirAll(dir, 0755); err != nil {
			log.Fatal("mkdir: ", err)
		}
	}

	app := &App{
		db:            db,
		cfg:           cfg,
		sessionSecret: []byte(cfg.SessionSecret),
		secureCookie:  cfg.SecureCookie,
		trustProxy:    cfg.TrustProxy,
		uploadsDir:    cfg.UploadsDir,
		backupDir:     cfg.BackupDir,
		dbPath:        cfg.DBPath,
		siteURL:       cfg.SiteURL,
		setupToken:    setupToken,
		limiter:       newLoginLimiter(),
	}
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	log.Printf("Раки в Пене listening on %s (admin: %s/admin)", cfg.Addr, cfg.SiteURL)
	log.Fatal(server.ListenAndServe())
}

func (a *App) handler() http.Handler {
	mux := a.routes()
	return recoverMiddleware(logMiddleware(securityHeaders(mux, a.secureCookie)))
}

func (a *App) routes() *http.ServeMux {
	mux := http.NewServeMux()

	// Public API
	mux.HandleFunc("GET /api/v1/health", a.handleHealth)
	mux.HandleFunc("GET /api/v1/site", a.handleSiteSettings)
	mux.HandleFunc("GET /api/v1/categories", a.handlePublicCategories)
	mux.HandleFunc("GET /api/v1/products", a.handlePublicProducts)
	mux.HandleFunc("GET /api/v1/products/{id}", a.handlePublicProduct)
	mux.HandleFunc("POST /api/v1/cart", a.handleCreateCart)
	mux.HandleFunc("GET /api/v1/cart", a.handleGetCart)
	mux.HandleFunc("POST /api/v1/cart/items", a.handleAddCartItem)
	mux.HandleFunc("PATCH /api/v1/cart/items/{id}", a.handleUpdateCartItem)
	mux.HandleFunc("DELETE /api/v1/cart/items/{id}", a.handleDeleteCartItem)
	mux.HandleFunc("POST /api/v1/orders", a.handlePublicCreateOrder)

	// First-run setup
	mux.HandleFunc("GET /setup", a.handleSetupPage)
	mux.HandleFunc("POST /api/v1/setup", a.handleSetup)

	// Admin auth
	mux.HandleFunc("POST /api/v1/admin/login", a.handleLogin)
	mux.HandleFunc("POST /api/v1/admin/logout", a.requireRoles(a.handleLogout, "admin", "manager"))
	mux.HandleFunc("GET /api/v1/admin/me", a.requireRoles(a.handleMe, "admin", "manager"))

	// Admin dashboard (administrator only)
	mux.HandleFunc("GET /api/v1/admin/dashboard", a.requireAdmin(a.handleDashboard))

	// Admin catalog: managers may view the menu, only admins may change it.
	mux.HandleFunc("GET /api/v1/admin/categories", a.requireRoles(a.handleAdminCategories, "admin", "manager"))
	mux.HandleFunc("POST /api/v1/admin/categories", a.requireAdmin(a.handleCreateCategory))
	mux.HandleFunc("PUT /api/v1/admin/categories/{id}", a.requireAdmin(a.handleUpdateCategory))
	mux.HandleFunc("DELETE /api/v1/admin/categories/{id}", a.requireAdmin(a.handleDeleteCategory))
	mux.HandleFunc("GET /api/v1/admin/products", a.requireRoles(a.handleAdminProducts, "admin", "manager"))
	mux.HandleFunc("POST /api/v1/admin/products", a.requireAdmin(a.handleCreateProduct))
	mux.HandleFunc("PUT /api/v1/admin/products/{id}", a.requireAdmin(a.handleUpdateProduct))
	mux.HandleFunc("DELETE /api/v1/admin/products/{id}", a.requireAdmin(a.handleDeleteProduct))
	mux.HandleFunc("GET /api/v1/admin/products/{id}/variants", a.requireRoles(a.handleAdminProductVariants, "admin", "manager"))
	mux.HandleFunc("GET /api/v1/admin/products/{id}/preparations", a.requireRoles(a.handleAdminPreparations, "admin", "manager"))
	mux.HandleFunc("PUT /api/v1/admin/products/{id}/preparations", a.requireAdmin(a.handleSavePreparations))

	// Orders: only the administrator sees and manages them. A manager may create a new order.
	mux.HandleFunc("GET /api/v1/admin/orders", a.requireAdmin(a.handleAdminOrders))
	mux.HandleFunc("POST /api/v1/admin/orders", a.requireRoles(a.handleAdminCreateOrder, "admin", "manager"))
	mux.HandleFunc("GET /api/v1/admin/orders/{id}", a.requireAdmin(a.handleAdminOrder))
	mux.HandleFunc("DELETE /api/v1/admin/orders/{id}", a.requireAdmin(a.handleDeleteOrder))
	mux.HandleFunc("PATCH /api/v1/admin/orders/{id}/status", a.requireAdmin(a.handleUpdateOrderStatus))
	mux.HandleFunc("GET /api/v1/admin/orders/{id}/history", a.requireAdmin(a.handleOrderHistory))

	// Admin staff, settings and service tools (administrator only)
	mux.HandleFunc("GET /api/v1/admin/staff", a.requireAdmin(a.handleListStaff))
	mux.HandleFunc("POST /api/v1/admin/staff", a.requireAdmin(a.handleCreateStaff))
	mux.HandleFunc("PATCH /api/v1/admin/staff/{id}", a.requireAdmin(a.handleUpdateStaff))
	mux.HandleFunc("GET /api/v1/admin/settings", a.requireAdmin(a.handleAdminSettings))
	mux.HandleFunc("PUT /api/v1/admin/settings", a.requireAdmin(a.handleSaveSettings))

	// Files and backups
	mux.HandleFunc("POST /api/v1/admin/upload", a.requireAdmin(a.handleUpload))
	mux.HandleFunc("GET /api/v1/admin/backup", a.requireAdmin(a.handleBackup))
	mux.HandleFunc("GET /uploads/{name}", a.handleUploadedFile)

	// Embedded frontend
	sub, err := fs.Sub(webAssets, "web")
	if err != nil {
		log.Fatal("embedded web: ", err)
	}
	fileServer := http.FileServer(http.FS(sub))
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		fileServer.ServeHTTP(w, r)
	})
	mux.Handle("GET /css/", static)
	mux.Handle("GET /js/", static)
	mux.Handle("GET /img/", static)
	mux.Handle("GET /fonts/", static)

	mux.HandleFunc("GET /admin", a.serveAdmin)
	mux.HandleFunc("GET /admin/", a.serveAdmin)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/img/favicon.svg", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /robots.txt", a.handleRobots)
	mux.HandleFunc("GET /sitemap.xml", a.handleSitemap)

	mux.HandleFunc("GET /", a.servePublic)

	return mux
}

func (a *App) servePublic(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimSuffix(r.URL.Path, "/") {
	case "", "/", "/menu", "/about", "/delivery", "/contacts":
		a.serveEmbeddedHTML(w, "index.html")
	default:
		http.NotFound(w, r)
	}
}

func (a *App) serveAdmin(w http.ResponseWriter, r *http.Request) {
	count, err := a.staffCount(r.Context())
	if err == nil && count == 0 {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	a.serveEmbeddedHTML(w, "admin.html")
}

func (a *App) serveEmbeddedHTML(w http.ResponseWriter, name string) {
	data, err := webAssets.ReadFile("web/" + name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := a.db.PingContext(r.Context()); err != nil {
		fail(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "raki-v-pene"})
}

func (a *App) handleSiteSettings(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings(r.Context(), a.db)
	if err != nil {
		fail(w, http.StatusInternalServerError, "не удалось загрузить настройки")
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (a *App) handleUploadedFile(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.PathValue("name"))
	if name == "." || name == "/" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, filepath.Join(a.uploadsDir, name))
}

func (a *App) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte("User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /setup\nDisallow: /api/\n\nSitemap: " + a.siteURL + "/sitemap.xml\n"))
}

func (a *App) handleSitemap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	base := strings.TrimRight(a.siteURL, "/")
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n" +
		`<url><loc>` + base + `/</loc><changefreq>weekly</changefreq><priority>1.0</priority></url>` + "\n" +
		`<url><loc>` + base + `/#menu</loc><changefreq>weekly</changefreq><priority>0.9</priority></url>` + "\n" +
		`</urlset>` + "\n"))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/admin" || r.URL.Path == "/admin/" {
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Printf("%d %s %s %s", status, r.Method, r.URL.RequestURI(), time.Since(start).Round(time.Millisecond))
		}
	})
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v %s %s", rec, r.Method, r.URL.Path)
				fail(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'")
		if secure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// Ensure context import is used even if future handlers are removed.
var _ = context.Background
