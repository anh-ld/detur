package api

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTokenMalformed(t *testing.T) {
	now := time.Now()
	for _, tok := range []string{"", "not-a-token", "12345", "abc.def", "1760426400.", ".abcdef"} {
		if _, ok := verifyToken(tok, "s3cret", now); ok {
			t.Errorf("malformed token %q must fail", tok)
		}
	}
}

func TestElevateLockPerPeer(t *testing.T) {
	p := &portalServer{adminPassword: "s3cret", adminHours: 12, adminLocks: map[string]*peerLock{}}
	post := func(peer, pw string) int {
		r := httptest.NewRequest("POST", "/api/admin/session", strings.NewReader(`{"password":"`+pw+`"}`))
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		p.elevate(w, r)
		return w.Code
	}

	start := time.Now()
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); post("10.0.0.1:1000", "wrong") }()
	}
	time.Sleep(50 * time.Millisecond)
	if code := post("10.0.0.2:2000", "s3cret"); code != http.StatusOK {
		t.Fatalf("other peer login = %d; want 200", code)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("other peer waited %v behind a failed burst; want no queueing", d)
	}
	wg.Wait()
	if d := time.Since(start); d < 2*time.Second {
		t.Errorf("two wrong guesses from one peer took %v; want >= 2s (serialized)", d)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	go func() {
		r := httptest.NewRequest("POST", "/api/admin/session", strings.NewReader(`{"password":"wrong"}`)).WithContext(ctx)
		r.RemoteAddr = "10.0.0.3:3000"
		p.elevate(httptest.NewRecorder(), r)
	}()
	time.Sleep(70 * time.Millisecond)
	waitStart := time.Now()
	if code := post("10.0.0.3:3000", "s3cret"); code != http.StatusOK {
		t.Fatalf("after canceled guess login = %d; want 200", code)
	}
	if d := time.Since(waitStart); d < 850*time.Millisecond {
		t.Errorf("canceled guess released peer lock early: waited %v; want >= 850ms", d)
	}
	if n := len(p.adminLocks); n != 0 {
		t.Errorf("adminLocks holds %d idle entries; want 0", n)
	}
}

func TestSessionCookieSecure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tls   bool
		proto string
		want  bool
	}{
		{"plain http loopback", false, "", false},
		{"gateway https", false, "https", true},
		{"gateway HTTPS uppercase", false, "HTTPS", true},
		{"gateway http", false, "http", false},
		{"tls here", true, "", true},
	} {
		r := httptest.NewRequest("POST", "/api/admin/session", nil)
		if tc.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if tc.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		if got := sessionCookie(r, "v", 60).Secure; got != tc.want {
			t.Errorf("%s: Secure = %v; want %v", tc.name, got, tc.want)
		}
		if got := sessionCookie(r, "", -1).Secure; got != tc.want {
			t.Errorf("%s (clear): Secure = %v; want %v", tc.name, got, tc.want)
		}
	}
}

func TestPortalAntiFramingHeaders(t *testing.T) {
	portal, _, _ := newPortalEnv(t)
	for _, path := range []string{"/", "/api/apps"} {
		resp, _ := portalReq(t, portal, http.MethodGet, path, "", nil)
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s X-Frame-Options = %q; want DENY", path, got)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
			t.Errorf("%s CSP = %q; want frame-ancestors 'none'", path, got)
		}
	}
}

func TestAdminTokenCappedBySessionHours(t *testing.T) {
	const pw = "correct horse battery staple"
	portal, _, _ := newPortalEnvAdmin(t, pw, 12)
	for hours, want := range map[int]bool{12: true, 72: false} {
		token, _ := mintToken(pw, hours, time.Now())
		_, b := portalReq(t, portal, http.MethodGet, "/api/admin/session", "", map[string]string{"Cookie": adminCookie + "=" + token})
		if got := strings.Contains(string(b), `"admin":true`); got != want {
			t.Errorf("token %dh: body %s; want admin=%v", hours, b, want)
		}
	}
}
