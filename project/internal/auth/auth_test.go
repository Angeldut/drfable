package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func cookieFor(t *testing.T, id string) *http.Cookie {
	w := httptest.NewRecorder()
	SetSessionCookie(w, id, time.Now().Add(time.Hour))
	return w.Result().Cookies()[0]
}

func TestSignedCookieRoundTrip(t *testing.T) {
	Configure("0123456789abcdef", false)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookieFor(t, "abc123"))
	id, ok := SessionIDFromRequest(r)
	if !ok || id != "abc123" {
		t.Fatalf("got %q %v", id, ok)
	}
}

func TestForgedCookieRejected(t *testing.T) {
	Configure("0123456789abcdef", false)
	for _, v := range []string{"abc123", "abc123.", "abc123.bogus", ".sig", ""} {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(&http.Cookie{Name: CookieName, Value: v})
		if _, ok := SessionIDFromRequest(r); ok {
			t.Fatalf("cookie %q must be rejected", v)
		}
	}
	Configure("another-secret-value", false)
	c := cookieFor(t, "abc123")
	Configure("0123456789abcdef", false)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(c)
	if _, ok := SessionIDFromRequest(r); ok {
		t.Fatal("cookie signed with another secret must be rejected")
	}
}

func TestSecureFlag(t *testing.T) {
	Configure("0123456789abcdef", true)
	if !cookieFor(t, "x").Secure {
		t.Fatal("Secure flag expected")
	}
}
