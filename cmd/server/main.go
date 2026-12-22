// Command server keeps a daily history of player values, rosters and forecasts
// in Postgres, and serves the dashboard and its JSON API.
//
//	server             collect daily and serve the dashboard
//	server collect     collect once, for running from cron
//	server backfill    load past prices, rosters and forecasts
//
// Settings are environment variables: DATABASE_URL and SLEEPER_USER are
// required; SLEEPER_LEAGUE, SITE_PASSWORD, ADDR and CACHE_DIR are optional.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/app"
	"github.com/Kieranshb/football-fantasy-tools/internal/espn"
	"github.com/Kieranshb/football-fantasy-tools/internal/fetch"
	"github.com/Kieranshb/football-fantasy-tools/internal/model"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
	"github.com/Kieranshb/football-fantasy-tools/internal/store"
	"github.com/Kieranshb/football-fantasy-tools/internal/weather"
	"github.com/Kieranshb/football-fantasy-tools/internal/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	url, user := os.Getenv("DATABASE_URL"), os.Getenv("SLEEPER_USER")
	if url == "" || user == "" {
		return errors.New("set DATABASE_URL and SLEEPER_USER")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := store.Open(ctx, url)
	if err != nil {
		return err
	}
	defer st.Close()

	cache := os.Getenv("CACHE_DIR")
	if cache == "" {
		cache = filepath.Join(os.TempDir(), "football-fantasy-tools")
	}
	f := fetch.New(cache)
	deps := app.Deps{Sleeper: sleeper.New(f), ESPN: espn.New(f), Weather: weather.New(f)}
	opt := app.Options{Username: user, LeagueID: os.Getenv("SLEEPER_LEAGUE"), Weights: model.DefaultWeights()}

	switch cmd {
	case "collect":
		return app.Collect(ctx, opt, deps, st)
	case "backfill":
		if err := app.Collect(ctx, opt, deps, st); err != nil {
			log.Println("collect:", err)
		}
		return app.Backfill(ctx, opt, deps, st, app.DefaultHistory)
	case "serve":
		return serve(ctx, opt, deps, st)
	}
	return fmt.Errorf("unknown command %q: use serve, collect or backfill", cmd)
}

func serve(ctx context.Context, opt app.Options, deps app.Deps, st *store.Store) error {
	addr, password := os.Getenv("ADDR"), os.Getenv("SITE_PASSWORD")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	if host, _, _ := net.SplitHostPort(addr); password == "" && host != "127.0.0.1" && host != "localhost" {
		log.Println("warning: SITE_PASSWORD isn't set, so anyone who can reach this address can read your data")
	}
	go daily(ctx, opt, deps, st)

	srv := &http.Server{Addr: addr, Handler: web.Handler(st, web.Live{Options: opt, Deps: deps}, web.Dist(), password), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		stopping, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(stopping)
	}()
	log.Println("listening on", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// daily collects once a UTC day, checking hourly so a restart doesn't cost a
// day. If a source was down, it tries again the next hour. The first ever run
// also backfills.
func daily(ctx context.Context, opt app.Options, deps app.Deps, st *store.Store) {
	retry := false
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		last, err := st.LastCollected(ctx)
		if err != nil {
			log.Println("database:", err)
		} else if retry || last.Format("2006-01-02") != time.Now().UTC().Format("2006-01-02") {
			log.Println("collecting")
			err := app.Collect(ctx, opt, deps, st)
			retry = err != nil
			if retry {
				log.Println("collect, will retry in an hour:", err)
			} else {
				log.Println("collected")
			}
			if now, err := st.LastCollected(ctx); err == nil && last.IsZero() && !now.IsZero() {
				log.Println("first run: loading past data, which takes a few minutes")
				if err := app.Backfill(ctx, opt, deps, st, app.DefaultHistory); err != nil {
					log.Println("backfill:", err, "- run `server backfill` to finish it")
				} else {
					log.Println("past data loaded")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
