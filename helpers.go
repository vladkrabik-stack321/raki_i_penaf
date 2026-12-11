package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			fail(w, http.StatusBadRequest, "пустой запрос")
		} else {
			fail(w, http.StatusBadRequest, "некорректный JSON")
		}
		return false
	}
	return true
}

func formatRubles(kopecks int64) string {
	rubles := kopecks / 100
	negative := rubles < 0
	if negative {
		rubles = -rubles
	}
	raw := strconv.FormatInt(rubles, 10)
	var parts []string
	for len(raw) > 3 {
		parts = append([]string{raw[len(raw)-3:]}, parts...)
		raw = raw[:len(raw)-3]
	}
	parts = append([]string{raw}, parts...)
	out := strings.Join(parts, " ")
	if negative {
		out = "-" + out
	}
	return out + " ₽"
}

func displayPrice(min, max int64) string {
	if max <= 0 {
		max = min
	}
	if max > min {
		return "от " + formatRubles(min)
	}
	return formatRubles(min)
}

var translitMap = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "h", 'ц': "c", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "",
	'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := true
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if tr, ok := translitMap[r]; ok {
			if tr != "" {
				b.WriteString(tr)
				lastDash = false
			}
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "category"
	}
	return out
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

const publicCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomPublicCode() (string, error) {
	var b strings.Builder
	b.WriteString("RP-")
	for i := 0; i < 6; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(publicCodeAlphabet))))
		if err != nil {
			return "", err
		}
		b.WriteByte(publicCodeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

func (a *App) clientIP(r *http.Request) string {
	if a.trustProxy {
		for _, header := range []string{"X-Real-IP", "X-Forwarded-For"} {
			value := strings.TrimSpace(r.Header.Get(header))
			if value == "" {
				continue
			}
			first := strings.TrimSpace(strings.Split(value, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func intToBool(v int) bool { return v == 1 }

func trimLen(s string, max int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > max {
		return string([]rune(s)[:max])
	}
	return s
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func validSaleMode(s string) bool {
	return s == "" || s == "dine_in" || s == "takeaway"
}

func normalizeCode(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid id")
	}
	return id, nil
}
