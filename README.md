# football-fantasy-tools

Command-line tools for running a [Sleeper](https://sleeper.com) fantasy football team, built with dynasty leagues in mind. They read your league's own scoring and lineup slots, so the advice fits your format rather than generic PPR.

- Set the best lineup each week, using projections, Vegas lines, matchups, weather and injuries
- See where your roster is thin compared with every other team
- Find free agents worth picking up, and who to drop
- Plan your rookie draft
- Forecast which players will still be starters in three years
- Find fair trades, or check one you've been offered

You only need your Sleeper username: no password, no API key. The tool only reads public data and never changes anything in your league.

## Quick start

You need [Go](https://go.dev/dl/) 1.24 or newer.

```sh
git clone https://github.com/Kieranshb/football-fantasy-tools.git
cd football-fantasy-tools
go build -o sleeper-lineup ./cmd/sleeper-lineup

export SLEEPER_USER=yourname      # or pass -user yourname each time
./sleeper-lineup                  # this week's lineup
./sleeper-lineup gaps
```

If you're in several leagues, the tool picks your only dynasty league. Otherwise it lists them so you can pass `-league <id>` (or set `SLEEPER_LEAGUE`).

## Commands

| Command | What it shows |
|---|---|
| `sleeper-lineup` | Best lineup this week |
| `sleeper-lineup gaps` | Where your roster is thin compared with every team in the league. `-v` lists your players at each position |
| `sleeper-lineup adds` | Free agents worth picking up, who to drop, IR moves. `-n 20` for longer lists |
| `sleeper-lineup draft` | Your rookie picks, projected slots, prospects likely to be there, and the top of the board |
| `sleeper-lineup outlook` | Three-year forecast for your players, the best free agents, and where the model and the market disagree |
| `sleeper-lineup trade` | Fair trades that would help both teams. Check one with `-give "Player A, 2027 2nd" -get "Player B"` |

The command goes before the flags: `sleeper-lineup gaps -user <name>`. Run with `-h` to see every flag.

**Saving reports.** Add `-save` to keep a copy in `reports/`, for example `reports/gaps-2026-12-22.txt`, or `.json` with `-json`. Git ignores that folder, so your reports stay on your computer.

## Fitting it to your league

| What | How it adapts |
|---|---|
| Scoring, lineup slots, IR rules, FAAB | Read from Sleeper automatically |
| Rookie draft order | Worst record first by default. Use `-draft-order maxpf` if your league goes by fewest potential points |
| Rookie board | Built in for superflex. Pass your own with `-prospects file.csv` |
| Outlook forecasts | The built-in model is for 12-team superflex with half PPR, tight end premium and first-down points. If your league differs, the tool says so and prints the command to train your own |

Training your own takes a few minutes and needs Python:

```sh
pip install pandas scikit-learn
python training/train.py --season 2026 --league <your league id>
```

It writes to `models/<league id>`, which git ignores, and the tool uses it from then on when run from this folder.

**How gaps work.** Each player's rating is the average of season and last-four-games points per game, discounted if they've played few games. The tool builds every team's best lineup to see how many of each position a typical team really starts, then ranks you on:

- **NOW:** those starters
- **DEPTH:** the next two behind them
- **DYNASTY:** everyone you hold there, by Sleeper's dynasty ADP (the superflex list if your league starts two QBs)

Bottom third counts as weak, top third as strong. Injuries are ignored here. Draft picks aren't counted.

**How adds work.** "Would improve this week's lineup" re-solves your lineup with each free agent added, using raw projections. The stash score (0-100) is a rule of thumb: up to 40 for dynasty ADP, 25 for role (touches + targets and whether they're growing; snap share for QBs), 15 for how many leagues are adding him and 10 if he fills a gap, reduced once a player is past his position's usual peak age. Weights are in `internal/analysis/adds.go`.

**How draft works.** Teams that missed the playoffs pick first. Sleeper doesn't say how a league orders them, so check with your commissioner: the default is worst regular-season record, ties to whoever scored less. Playoff slots (`~`) firm up as the bracket finishes. Once Sleeper rolls over to the new season, add `-season 2026` to keep using 2026 results.

The board is `internal/prospects/2027.csv`: the average rank across three superflex boards (thebigboard.gg, fantasytrade.pro and clutchdynastyco.com, December 2026), plus 8 for each board that leaves a player out. It's a snapshot, so edit it or pass your own with `-prospects file.csv`. Only `name`, `pos` and `avg_rank` are required. Set `status` to `returning` to remove someone who goes back to school; any other text shows up as a note.

**How trade works.** Each deal is judged two ways:

- **VALUE** is the market price from [Dynasty Dealer](https://www.dynastydealer.com), which works it out from real Sleeper trades, minus what a good free agent costs. Without that step, three bench players would add up to a star.
- **LINEUP** is how many more starter seasons your best lineup should produce over three years, using the outlook forecasts. A pick counts as an average player of the same price, for the years he'd be on your team.

A trade is fair when the sides are within 8%. In a two-for-one, whoever gives up the best player should get 25% extra; that figure is a rule of thumb. Ideas only include deals that help you without hurting the other team. A caution appears when you'd get an RB, WR or TE aged 27 or older: on past expert prices, that group lost about 40% of its value over the next year. It doesn't change the verdict. Name picks by round (`2027 1st`) or slot (`2027 1.04`). The prices suit superflex leagues.

## The server

`cmd/server` keeps a daily history in Postgres and serves a dashboard, made for your phone as much as your computer:

- **This week:** your best lineup, what to swap, and free agents worth picking up
- **Market:** which players are gaining and losing value
- **League:** every team's value over time, and where your roster is thin
- **Trade:** fair trades that would help you, and a check on any offer
- **Draft:** your rookie picks, who's likely to be there for each, and the full rookie board

You need [Docker](https://docs.docker.com/get-docker/). Create a file called `.env` next to `compose.yaml`:

```
SLEEPER_USER=yourname
```

Then run `docker compose up --build` and open [localhost:8080](http://localhost:8080). The first run loads past data, which takes a few minutes: expert prices since 2020, every past week of your league's rosters, and how the model did in seasons it hadn't seen. After that it collects once a day while it's running.

Player photos and team logos load from Sleeper's site, and your browser turns the logos into pixel art. Without internet access you just see names and teams.

The dashboard gets its data from these, which return JSON:

| Address | What it returns |
|---|---|
| `localhost:8080/api/lineup` | This week's best lineup, against the one you've set |
| `localhost:8080/api/team` | Gaps, free agents and draft picks |
| `localhost:8080/api/trade` | Trade ideas, or a verdict with `?give=Player A&get=Player B` |
| `localhost:8080/api/movers?days=30` | Players gaining and losing value, marked as yours, taken or a free agent |
| `localhost:8080/api/teams` | Every team's total value over time. Players only: past pick ownership isn't available |
| `localhost:8080/api/report-card` | What the model said against what happened |
| `localhost:8080/healthz` | Whether it's up |

Optional settings for `.env`: `SLEEPER_LEAGUE` if you're in several leagues, `SITE_PASSWORD` to require a password, and `DB_PASSWORD`. **Set both passwords before putting it anywhere other people can reach.** The history lives in a Docker volume, and `docker compose down -v` deletes it.

Market and League use expert values, which go back years. Trade uses market prices from Dynasty Dealer, which also cover picks. The same player can be worth quite different numbers on each.

**Changing the dashboard.** It's in `web/`, written in [Solid](https://www.solidjs.com) 2.0, and Go embeds the built files. You need Node 22.18 or newer. With the server running:

```sh
cd web
npm install
npm run dev     # reloads as you edit
npm test
npm run build   # only needed if you build the server without Docker
```

To run the database tests, point `TEST_DATABASE_URL` at a throwaway Postgres; they wipe it.

## The outlook model

**The question it answers:** will this player have a *starter season*? That means 8+ games at a points-per-game inside the league's top 24 QBs, 33 RBs, 46 WRs or 16 TEs, which is how many a 12-team superflex league really starts. With your own model, those numbers come from your league's slots.

**What it uses:** scoring this year, last year and at his best; workload and whether it's growing; share of his team's targets (rushing yards for QBs); games played; age; experience; and where he was drafted. It's one logistic regression per position and horizon, trained on every NFL season since 2003 under your league's scoring. A gradient-boosted model was no more accurate, so the simpler one stayed. The forecast is then blended with expert dynasty values, which know about injuries, trades and depth charts.

**How good the stats model is,** tested only on seasons after the ones it trained on (skill: 0 = guessing the average, 1 = perfect):

| Starter next year, 2014-2025 | Model | Last year's scoring only |
|---|---|---|
| QB | 0.488 | 0.444 |
| RB | 0.415 | 0.385 |
| WR | 0.493 | 0.445 |
| TE | 0.429 | 0.407 |

- On 2026 alone it only tied last year's scoring for picking next year's starters. Its edge is bigger further out: for WRs three years ahead, 0.41 against 0.30.
- Blending in expert values helped at every position and time span. Skill for a starter next year, 2020-25:

| | Stats only | Experts only | Blend |
|---|---|---|---|
| QB | 0.516 | 0.536 | 0.557 |
| RB | 0.478 | 0.509 | 0.511 |
| WR | 0.540 | 0.525 | 0.545 |
| TE | 0.450 | 0.451 | 0.456 |

- Two and three years out, the blend beats stats alone but only about ties the experts.
- Tried and left out because they added nothing: expected fantasy points, snap counts, and combine results for rookies.
- Where the stats model ranked players 8+ spots above the market, they started more often the next year (41% against 36% for those it ranked 8+ below), but less often by year three (20% against 30%). Treat those gaps as win-now signals, not long-term ones.

**What it can't see:** the stats don't know why a player missed time or what changed around him. Expert values fill in some of that, but a star coming off an injury can still look worse than he is.

**Rookies** (`draft`) get odds from projected NFL draft round alone, since they have no NFL stats yet.

**Retrain** once a year, or if scoring or lineup slots change. The script prints test results like these for your league. Without `--league` it rebuilds the built-in model.


## How a player is scored

```
score = base × injury × vegas × matchup × weather
```

| Factor | Source | Effect (defaults) |
|---|---|---|
| **base** | Sleeper projections (Rotowire). Re-scored with **your league's `scoring_settings`**, including TE premium (`bonus_rec_te`), 6-pt passing TDs and tiered DEF points-allowed and yards-allowed. | none; this is the starting number |
| **injury** | Sleeper player DB | Out/IR/PUP/Sus = 0, Doubtful ×0.25, Questionable ×0.85 |
| **vegas** | ESPN scoreboard line → implied team total `(O/U − spread)/2` | ±0.5 elasticity vs 22.5-pt average, capped ±12%. DEF uses the *opponent's* total, inverted. K gets half weight. IDP is skipped. |
| **matchup** | Last 6 weeks of Sleeper actual stats → fantasy points each defense allowed to each position under your scoring, shrunk toward average | ±0.35 elasticity, capped ±12% |
| **weather** | Open-Meteo forecast for the kickoff window, at a built-in table of stadium coordinates. Domes and retractable roofs are skipped. | Wind >15 mph: QB/WR/TE −1.2%/mph (max −15%), K −2%/mph above 12 (max −30%), DEF up to +10%, RB +3%. Rain/snow: passing and K −5%, DEF +5%. Below 20°F: passing −3%, K −5%. |
| **bye** | Schedule | 0 |

**First downs:** Sleeper's projected first downs are just yards ÷ 10, about two to three times too many. If your league scores them, the tool uses yards × the rate each position actually gained first downs at over the same trailing weeks.

The base projection already accounts for some of this, so the adjustments are kept small and capped. They mainly break ties and catch late changes like a wind forecast, a moved line or a Friday injury tag. You can tune them with `-w-vegas`, `-w-matchup` and `-w-q`, or edit `model.DefaultWeights()`.

## Dynasty and game-day handling

- **Taxi squad and IR are excluded.** A rookie on your taxi squad is never recommended to start.
- **Games that have already kicked off are locked.** A starter whose game has started stays in their slot. A bench player whose game has started can't be moved in. This lets you re-run it on Sunday morning after Thursday night.
- The **"Changes"** section compares the recommendation with the lineup currently set in Sleeper.

## Caching

Responses are cached under your OS cache directory (`-cache`, `-refresh` to bypass):

| Data | Cached for |
|---|---|
| Player DB | 12 hours (Sleeper asks callers to fetch it at most daily) |
| Projections | 1 hour |
| Completed weeks of stats | forever |
| Forecasts | 1 hour |
| Rosters | never cached |

## Data sources and caveats

- `api.sleeper.app/v1/...` is Sleeper's documented public API. `/projections/...` and `/stats/...` are undocumented endpoints that the Sleeper app uses, so they could change without notice.
- ESPN's `site.api.espn.com` scoreboard is also unofficial. If it fails, the tool falls back to opponents taken from Sleeper's projections. In that case there are no Vegas totals, weather or kickoff locks, and it shows a warning.
- Weather uses the home team's stadium. International games and neutral-site games will use the wrong location.

## Layout

```
cmd/sleeper-lineup   CLI flags and output
internal/app         wiring and lock logic
internal/sleeper     Sleeper client
internal/espn        schedule, venue and odds
internal/weather     Open-Meteo and stadium table
internal/scoring     league-specific fantasy points
internal/analysis    roster gaps, free agents and draft picks
internal/prospects   rookie board (CSV)
internal/outlook     three-year forecast model
internal/trade       trade values, ideas and verdicts
training/train.py    trains and tests that model
cmd/server           daily collector, dashboard and JSON API
internal/store       Postgres schema and queries
internal/web         the API, and the built dashboard
web                  the dashboard's source (Solid)
internal/model       adjustments and defense-vs-position
internal/lineup      slot eligibility and Hungarian solver (checked against brute force)
internal/fetch       HTTP with a disk cache
```

`go test ./...` runs an end-to-end test against a fake server. The fake data covers a taxi stud, an OUT starter, a locked Thursday player, Buffalo wind and TE premium.

## Ideas for v2

- Floor and ceiling (variance) mode for when you're a big underdog in your head-to-head matchup
- Your fantasy opponent's projected total, and win probability
- Count draft picks in the dynasty rankings

## Credits

Stats and draft history come from [nflverse](https://github.com/nflverse/nflverse-data); player IDs and expert values from [dynastyprocess](https://github.com/dynastyprocess/data); trade values by [Dynasty Dealer](https://www.dynastydealer.com); weather from [Open-Meteo](https://open-meteo.com). This project isn't affiliated with Sleeper, ESPN or the NFL. Forecasts are estimates, not promises.
