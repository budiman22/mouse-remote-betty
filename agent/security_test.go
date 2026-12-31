package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func reqWithAuth(auth, rawurl string) *http.Request {
	r, _ := http.NewRequest(http.MethodGet, rawurl, nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	return r
}

func TestAuthorizedHeaderOnly(t *testing.T) {
	const tok = "0123456789abcdef0123456789abcdef"
	cases := []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"bearer benar", reqWithAuth("Bearer "+tok, "http://x/ping"), true},
		{"bearer huruf kecil", reqWithAuth("bearer "+tok, "http://x/ping"), true},
		{"token salah", reqWithAuth("Bearer salah", "http://x/ping"), false},
		{"tanpa header", reqWithAuth("", "http://x/ping"), false},
		{"token di URL ditolak", reqWithAuth("", "http://x/ping?token="+tok), false},
		{"skema lain ditolak", reqWithAuth("Basic "+tok, "http://x/ping"), false},
		{"bearer kosong", reqWithAuth("Bearer ", "http://x/ping"), false},
	}
	for _, c := range cases {
		if got := authorized(c.r, tok); got != c.want {
			t.Errorf("%s: authorized=%v, mau %v", c.name, got, c.want)
		}
	}
	if authorized(reqWithAuth("Bearer "+tok, "http://x/ping"), "") {
		t.Error("token agen kosong tidak boleh pernah sah")
	}
}

func TestRateLimiter(t *testing.T) {
	rl := newRateLimiter(10, 3) // 10/detik, burst 3
	now := time.Unix(1000, 0)
	rl.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if !rl.allow("100.64.0.1") {
			t.Fatalf("permintaan burst ke-%d harus lolos", i+1)
		}
	}
	if rl.allow("100.64.0.1") {
		t.Fatal("permintaan ke-4 dalam sekejap harus ditolak (429)")
	}
	if !rl.allow("100.64.0.2") {
		t.Fatal("IP lain tidak boleh ikut terblokir")
	}
	now = now.Add(200 * time.Millisecond) // +2 token
	if !rl.allow("100.64.0.1") || !rl.allow("100.64.0.1") {
		t.Fatal("sesudah 200ms harus ada 2 token lagi")
	}
	if rl.allow("100.64.0.1") {
		t.Fatal("token habis lagi, harus ditolak")
	}
	now = now.Add(time.Hour) // tidak melebihi burst
	for i := 0; i < 3; i++ {
		if !rl.allow("100.64.0.1") {
			t.Fatalf("sesudah lama diam, burst ke-%d harus lolos", i+1)
		}
	}
	if rl.allow("100.64.0.1") {
		t.Fatal("burst tidak boleh melebihi batas walau lama diam")
	}
}

func TestIntParamValidation(t *testing.T) {
	q := url.Values{"x": {"960"}, "bad": {"abc"}, "big": {"99999"}, "neg": {"-5"}}
	if n, err := intParam(q, "x", 0, 1919); err != nil || n != 960 {
		t.Errorf("x sah: n=%d err=%v", n, err)
	}
	for _, name := range []string{"bad", "big", "neg", "hilang"} {
		if _, err := intParam(q, name, 0, 1919); err == nil {
			t.Errorf("%s harus error (400), bukan nol diam-diam", name)
		}
	}
}

func TestCoordParamsBounds(t *testing.T) {
	ok := url.Values{"x": {"1919"}, "y": {"1079"}}
	if x, y, err := coordParams(ok, "x", "y", 1920, 1080); err != nil || x != 1919 || y != 1079 {
		t.Errorf("sudut layar sah: %d,%d err=%v", x, y, err)
	}
	for _, q := range []url.Values{
		{"x": {"1920"}, "y": {"0"}},
		{"x": {"0"}, "y": {"1080"}},
		{"x": {"-1"}, "y": {"0"}},
		{"x": {"0"}},
	} {
		if _, _, err := coordParams(q, "x", "y", 1920, 1080); err == nil {
			t.Errorf("%v harus error di luar layar", q)
		}
	}
}

func TestTextParamLimits(t *testing.T) {
	if _, err := textParam(url.Values{"text": {strings.Repeat("a", maxTextRunes)}}, "text", maxTextRunes); err != nil {
		t.Errorf("tepat batas harus lolos: %v", err)
	}
	if _, err := textParam(url.Values{"text": {strings.Repeat("a", maxTextRunes+1)}}, "text", maxTextRunes); err == nil {
		t.Error("melebihi batas harus error")
	}
	if _, err := textParam(url.Values{}, "text", maxTextRunes); err == nil {
		t.Error("teks kosong/hilang harus error")
	}
	// Batas dihitung per rune, bukan byte.
	if _, err := textParam(url.Values{"text": {strings.Repeat("é", maxKeysRunes)}}, "text", maxKeysRunes); err != nil {
		t.Errorf("rune multibyte tepat batas harus lolos: %v", err)
	}
}

func TestClientIP(t *testing.T) {
	r := reqWithAuth("", "http://x/ping")
	r.RemoteAddr = "100.64.1.2:54321"
	if got := clientIP(r); got != "100.64.1.2" {
		t.Errorf("clientIP=%q", got)
	}
}
