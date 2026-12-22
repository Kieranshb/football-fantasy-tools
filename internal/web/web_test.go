package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPassword(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for _, c := range []struct {
		set, given string
		want       int
	}{{"", "", 200}, {"secret", "", 401}, {"secret", "wrong", 401}, {"secret", "secret", 200}} {
		r := httptest.NewRequest("GET", "/api/teams", nil)
		if c.given != "" {
			r.SetBasicAuth("anyone", c.given)
		}
		w := httptest.NewRecorder()
		locked(c.set, ok).ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("password %q, given %q: got %d want %d", c.set, c.given, w.Code, c.want)
		}
	}
}

func TestNumber(t *testing.T) {
	for q, want := range map[string]int{"": 30, "days=7": 7, "days=0": 1, "days=9999": 730, "days=x": 30} {
		if got := number(httptest.NewRequest("GET", "/?"+q, nil), "days", 30, 1, 730); got != want {
			t.Errorf("%q: got %d want %d", q, got, want)
		}
	}
}
