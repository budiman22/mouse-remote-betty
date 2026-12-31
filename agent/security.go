package main

// Keamanan protokol v4.5 (hasil review Copilot + DeepSeek 2026-12-31):
// token hanya lewat header Authorization: Bearer (tidak lagi di URL,
// supaya tidak tercatat di log), rate limit per IP sumber, dan validasi
// parameter yang ketat. Berkas ini tanpa build tag supaya bisa diuji
// di Linux dengan `go test`.

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Batas masukan.
const (
	maxTextRunes  = 2000 // /type
	maxKeysRunes  = 500  // /key
	maxTitleRunes = 200  // /focus
	maxScrollN    = 100  // /scroll, satuan klik roda
)

// bearerToken mengambil token dari header "Authorization: Bearer <token>".
// Token di query string (?token=...) sengaja TIDAK diterima lagi.
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(h[len(prefix):])
}

// authorized memeriksa token header dengan perbandingan waktu-tetap.
// Token kosong tidak pernah sah, termasuk bila token agen kosong.
func authorized(r *http.Request, token string) bool {
	got := bearerToken(r)
	if got == "" || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// ---- rate limit per IP sumber (token bucket) ----

type rateBucket struct {
	tokens float64
	last   time.Time
}

type rateLimiter struct {
	mu    sync.Mutex
	rate  float64 // token per detik
	burst float64
	byIP  map[string]*rateBucket
	now   func() time.Time
}

func newRateLimiter(ratePerSec, burst float64) *rateLimiter {
	return &rateLimiter{rate: ratePerSec, burst: burst, byIP: map[string]*rateBucket{}, now: time.Now}
}

// allow mengembalikan true bila permintaan dari ip boleh lewat sekarang.
func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	b, ok := rl.byIP[ip]
	if !ok {
		if len(rl.byIP) >= 1024 {
			// Buang entri lama supaya peta tidak tumbuh tanpa batas.
			for k, v := range rl.byIP {
				if now.Sub(v.last) > time.Minute {
					delete(rl.byIP, k)
				}
			}
		}
		b = &rateBucket{tokens: rl.burst, last: now}
		rl.byIP[ip] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rl.rate
		if b.tokens > rl.burst {
			b.tokens = rl.burst
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// clientIP mengambil IP sumber tanpa port.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---- validasi parameter ----

// intParam membaca parameter bilangan bulat wajib dalam rentang [min,max].
// Hilang, bukan angka, atau di luar rentang = error (handler membalas 400),
// tidak lagi diam-diam menjadi nol.
func intParam(q url.Values, name string, min, max int) (int, error) {
	raw := q.Get(name)
	if raw == "" {
		return 0, fmt.Errorf("parameter %s wajib diisi", name)
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parameter %s harus bilangan bulat", name)
	}
	if n < min || n > max {
		return 0, fmt.Errorf("parameter %s di luar rentang %d..%d", name, min, max)
	}
	return n, nil
}

// coordParams membaca x,y dan memastikan di dalam layar sw x sh.
func coordParams(q url.Values, xName, yName string, sw, sh int) (int, int, error) {
	if sw <= 0 || sh <= 0 {
		return 0, 0, fmt.Errorf("ukuran layar tidak valid")
	}
	x, err := intParam(q, xName, 0, sw-1)
	if err != nil {
		return 0, 0, err
	}
	y, err := intParam(q, yName, 0, sh-1)
	if err != nil {
		return 0, 0, err
	}
	return x, y, nil
}

// textParam membaca parameter teks wajib dengan batas panjang (rune).
func textParam(q url.Values, name string, maxRunes int) (string, error) {
	s := q.Get(name)
	if s == "" {
		return "", fmt.Errorf("parameter %s wajib diisi", name)
	}
	if utf8.RuneCountInString(s) > maxRunes {
		return "", fmt.Errorf("parameter %s terlalu panjang (maks %d karakter)", name, maxRunes)
	}
	return s, nil
}
