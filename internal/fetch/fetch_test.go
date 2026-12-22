package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The dashboard asks for several reports at once, and they share cached files.
func TestCacheIsNeverHalfWritten(t *testing.T) {
	body := `"` + strings.Repeat("x", 1<<20) + `"`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer srv.Close()
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := New(dir)
			c.NoCache = i%2 == 0 // half rewrite the file while the rest read it
			var got string
			if err := c.GetJSON(context.Background(), srv.URL, time.Hour, &got); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestRetriesOnlyWhatMightPass(t *testing.T) {
	for _, c := range []struct {
		name         string
		status, fail int // how many times to answer with status before succeeding
		calls        int
		ok           bool
	}{
		{"recovers", 503, 1, 2, true},
		{"rate limited", 429, 2, 3, true},
		{"stays down", 502, 99, 3, false},
		{"not found", 404, 99, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if int(calls.Add(1)) <= c.fail {
					w.WriteHeader(c.status)
				}
				_, _ = w.Write([]byte("1"))
			}))
			defer srv.Close()
			_, err := New("").GetBytes(context.Background(), srv.URL, 0)
			if (err == nil) != c.ok || int(calls.Load()) != c.calls {
				t.Errorf("got %d calls, error %v", calls.Load(), err)
			}
		})
	}
}
