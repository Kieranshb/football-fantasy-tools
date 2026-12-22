package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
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

func TestPages(t *testing.T) {
	built := fstest.MapFS{"index.html": {Data: []byte("the app")}, "assets/a.js": {Data: []byte("script")}}
	for _, c := range []struct {
		ui         fstest.MapFS
		path, want string
		code       int
	}{
		{built, "/", "the app", 200},
		{built, "/index.html", "the app", 200},
		{built, "/market", "the app", 200},
		{built, "/assets/a.js", "script", 200},
		{built, "/assets/old.js", "not found", 404},
		{built, "/api/nope", "no such address", 404},
		{fstest.MapFS{}, "/", "hasn't been built", 404},
	} {
		w := httptest.NewRecorder()
		Handler(nil, Live{}, c.ui, "").ServeHTTP(w, httptest.NewRequest("GET", c.path, nil))
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: got %d %q, want %d %q", c.path, w.Code, w.Body, c.code, c.want)
		}
	}
}

func TestPasswordCoversPages(t *testing.T) {
	for _, p := range []string{"/", "/market", "/api/lineup", "/api/trade"} {
		w := httptest.NewRecorder()
		Handler(nil, Live{}, fstest.MapFS{}, "secret").ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s without the password: got %d", p, w.Code)
		}
	}
}

func TestBadInput(t *testing.T) {
	for _, p := range []string{"/api/trade?give=Someone", "/api/trade?get=Someone", "/api/lineup?league=../x", "/api/trade?give=a&get=" + strings.Repeat("a", 501)} {
		w := httptest.NewRecorder()
		Handler(nil, Live{}, fstest.MapFS{}, "").ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "error") {
			t.Errorf("%.40s: got %d %s", p, w.Code, w.Body)
		}
	}
}
