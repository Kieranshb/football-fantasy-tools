package web

import (
	"net/http"
	"strings"

	"github.com/Kieranshb/football-fantasy-tools/internal/app"
)

// maxNames is plenty for the longest trade, and stops anyone sending a book.
const maxNames = 500

// routes adds the reports that are worked out on request, not from the history.
func (l Live) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/lineup", get(func(r *http.Request) (any, error) {
		opt, err := l.options(r)
		if err != nil {
			return nil, err
		}
		return app.Run(r.Context(), opt, l.Deps)
	}))
	mux.HandleFunc("GET /api/team", get(func(r *http.Request) (any, error) {
		opt, err := l.options(r)
		if err != nil {
			return nil, err
		}
		return app.Analyze(r.Context(), opt, l.Deps, number(r, "limit", 5, 1, 50))
	}))
	mux.HandleFunc("GET /api/trade", get(func(r *http.Request) (any, error) {
		opt, err := l.options(r)
		if err != nil {
			return nil, err
		}
		give, want := strings.TrimSpace(r.URL.Query().Get("give")), strings.TrimSpace(r.URL.Query().Get("get"))
		if (give == "") != (want == "") {
			return nil, app.BadInput("name at least one player or pick on each side")
		}
		if len(give) > maxNames || len(want) > maxNames {
			return nil, app.BadInput("that's too many names")
		}
		return app.Trade(r.Context(), opt, l.Deps, give, want, number(r, "limit", 5, 1, 20))
	}))
}

func (l Live) options(r *http.Request) (app.Options, error) {
	opt := l.Options
	if id := r.URL.Query().Get("league"); id != "" {
		if strings.Trim(id, "0123456789") != "" {
			return opt, app.BadInput("a league ID is all digits")
		}
		opt.LeagueID = id
	}
	return opt, nil
}
