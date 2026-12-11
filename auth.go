package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "raki_admin"
	sessionLifetime   = 12 * time.Hour

	minPasswordLength = 10
	maxPasswordBytes  = 72
)

type sessionUser struct {
	Username    string
	DisplayName string
	Role        string
}

type contextKey string

const sessionUserKey contextKey = "session_user"

func currentUser(r *http.Request) (sessionUser, bool) {
	u, ok := r.Context().Value(sessionUserKey).(sessionUser)
	return u, ok
}

// pbkdf2SHA256 implements PBKDF2-HMAC-SHA256 for a single 32-byte block.
func pbkdf2SHA256(password string, salt []byte, iterations int) []byte {
	block := append(append([]byte{}, salt...), 0, 0, 0, 1)
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write(block)
	u := mac.Sum(nil)
	out := append([]byte{}, u...)
	for i := 1; i < iterations; i++ {
		mac = hmac.New(sha256.New, []byte(password))
		mac.Write(u)
		u = mac.Sum(nil)
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

func validatePassword(password string) error {
	if len([]rune(password)) < minPasswordLength {
		return fmt.Errorf("пароль должен быть не короче %d символов", minPasswordLength)
	}
	if len([]byte(password)) > maxPasswordBytes {
		return fmt.Errorf("пароль слишком длинный: максимум %d байта", maxPasswordBytes)
	}
	return nil
}

func normalizeUsername(raw string) (string, error) {
	username := strings.ToLower(strings.TrimSpace(raw))
	if len(username) < 3 || len(username) > 40 {
		return "", fmt.Errorf("логин должен быть от 3 до 40 символов")
	}
	for _, ch := range username {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '_' || ch == '-') {
			return "", fmt.Errorf("логин может содержать только латиницу, цифры, точку, дефис и подчёркивание")
		}
	}
	return username, nil
}

func hashPassword(password string) (string, error) {
	if err := validatePassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("не удалось захешировать пароль")
	}
	return string(hash), nil
}

func verifyPassword(password, stored string) bool {
	if strings.HasPrefix(stored, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil
	}
	// Старые базы хранят PBKDF2-хеш. После успешного входа он заменится на bcrypt.
	raw, err := base64.RawStdEncoding.DecodeString(stored)
	if err != nil || len(raw) < 17 {
		return false
	}
	salt := raw[:16]
	expected := raw[16:]
	got := pbkdf2SHA256(password, salt, 120000)
	return subtle.ConstantTimeCompare(got, expected) == 1
}

func passwordNeedsRehash(stored string) bool {
	return !strings.HasPrefix(stored, "$2")
}

type loginAttempt struct {
	Count int
	Reset time.Time
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string]*loginAttempt)}
}

func (l *loginLimiter) allowed(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.attempts[ip]
	if !ok {
		return true
	}
	if time.Now().After(a.Reset) {
		delete(l.attempts, ip)
		return true
	}
	return a.Count < 10
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.attempts[ip]
	if a == nil || time.Now().After(a.Reset) {
		a = &loginAttempt{Reset: time.Now().Add(5 * time.Minute)}
		l.attempts[ip] = a
	}
	a.Count++
}

func (l *loginLimiter) success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

func (a *App) makeSession(username, role string, exp time.Time) string {
	payload := fmt.Sprintf("%s|%s|%d", username, role, exp.Unix())
	mac := hmac.New(sha256.New, a.sessionSecret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *App) setSessionCookie(w http.ResponseWriter, username, role string) {
	value := a.makeSession(username, role, time.Now().Add(sessionLifetime))
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secureCookie,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(sessionLifetime.Seconds()),
	})
}

func (a *App) sessionClaims(r *http.Request) (sessionUser, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return sessionUser{}, false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 2 {
		return sessionUser{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return sessionUser{}, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return sessionUser{}, false
	}
	mac := hmac.New(sha256.New, a.sessionSecret)
	mac.Write(payload)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return sessionUser{}, false
	}
	fields := strings.Split(string(payload), "|")
	if len(fields) != 3 {
		return sessionUser{}, false
	}
	exp, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || time.Now().Unix() >= exp {
		return sessionUser{}, false
	}
	username, role := fields[0], fields[1]
	var dbRole, display string
	var active int
	err = a.db.QueryRow(`SELECT role,display_name,active FROM staff_users WHERE username=?`, username).Scan(&dbRole, &display, &active)
	if err != nil || active != 1 || dbRole != role {
		return sessionUser{}, false
	}
	return sessionUser{Username: username, DisplayName: display, Role: role}, true
}

func (a *App) requireRoles(next http.HandlerFunc, allowed ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := a.sessionClaims(r)
		if !ok {
			fail(w, http.StatusUnauthorized, "требуется авторизация")
			return
		}
		for _, role := range allowed {
			if user.Role == role {
				ctx := context.WithValue(r.Context(), sessionUserKey, user)
				next(w, r.WithContext(ctx))
				return
			}
		}
		fail(w, http.StatusForbidden, "недостаточно прав для этой операции")
	}
}

func (a *App) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return a.requireRoles(next, "admin")
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in LoginInput
	if !decodeJSON(w, r, &in) {
		return
	}
	ip := a.clientIP(r)
	if !a.limiter.allowed(ip) {
		fail(w, http.StatusTooManyRequests, "слишком много попыток входа. попробуйте через несколько минут")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || in.Password == "" {
		fail(w, http.StatusBadRequest, "укажите логин и пароль")
		return
	}
	var id int64
	var display, stored, role string
	var active int
	err := a.db.QueryRowContext(r.Context(), `SELECT id,display_name,password_hash,role,active FROM staff_users WHERE username=?`, in.Username).
		Scan(&id, &display, &stored, &role, &active)
	if err != nil || active != 1 || !verifyPassword(in.Password, stored) {
		a.limiter.fail(ip)
		fail(w, http.StatusUnauthorized, "неверный логин или пароль")
		return
	}
	a.limiter.success(ip)
	if passwordNeedsRehash(stored) {
		if hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost); err == nil {
			_, _ = a.db.ExecContext(r.Context(), `UPDATE staff_users SET password_hash=? WHERE id=?`, string(hash), id)
		}
	}
	a.setSessionCookie(w, in.Username, role)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      in.Username,
		"display_name":  display,
		"role":          role,
	})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secureCookie,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      user.Username,
		"display_name":  user.DisplayName,
		"role":          user.Role,
	})
}
