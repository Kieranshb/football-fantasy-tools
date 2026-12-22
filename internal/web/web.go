// Package web serves the saved history as JSON for the website.
package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/store"
)

// Handler serves the API. If password is set, everything but the health check
// needs it (any username, HTTP basic auth).
func Handler(st *store.Store, password string) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/leagues", get(func(r *http.Request) (any, error) { return st.Leagues(r.Context()) }))
	api.HandleFunc("GET /api/movers", get(func(r *http.Request) (any, error) {
		l, err := st.League(r.Context(), r.URL.Query().Get("league"))
		if err != nil {
			return nil, err
		}
		return st.Movers(r.Context(), l, number(r, "days", 30, 1, 730), number(r, "limit", 15, 1, 100))
	}))
	api.HandleFunc("GET /api/teams", get(func(r *http.Request) (any, error) {
		l, err := st.League(r.Context(), r.URL.Query().Get("league"))
		if err != nil {
			return nil, err
		}
		return st.TeamValues(r.Context(), l)
	}))
	api.HandleFunc("GET /api/report-card", get(func(r *http.Request) (any, error) {
		l, err := st.League(r.Context(), r.URL.Query().Get("league"))
		if err != nil {
			return nil, err
		}
		return st.ReportCard(r.Context(), l.ID, number(r, "limit", 10, 1, 50))
	}))

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := st.Ping(ctx); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	root.Handle("/", locked(password, api))
	return root
}

func locked(password string, next http.Handler) http.Handler {
	if password == "" {
		return next
	}
	want := sha256.Sum256([]byte(password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, given, _ := r.BasicAuth()
		got := sha256.Sum256([]byte(given))
		if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="football-fantasy-tools"`)
			http.Error(w, "password required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func get(f func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := f(r)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case errors.Is(err, store.ErrNoLeague):
			w.WriteHeader(http.StatusNotFound)
			v = map[string]string{"error": "league not found; pass ?league=<id>, or collect some data first"}
		case err != nil:
			log.Printf("%s: %v", r.URL.Path, err) // details stay in the log
			w.WriteHeader(http.StatusInternalServerError)
			v = map[string]string{"error": "something went wrong"}
		}
		_ = json.NewEncoder(w).Encode(v)
	}
}

func number(r *http.Request, name string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return max(lo, min(hi, n))
}
