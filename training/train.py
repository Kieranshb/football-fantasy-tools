"""Trains the player outlook model used by `sleeper-lineup outlook`.

    pip install pandas scikit-learn
    python training/train.py --season 2026 --league <sleeper league id>

Reads the league's scoring and lineup slots from Sleeper, downloads nflverse
stats (cached in training/data), scores every season since 2003 under those
rules, tests the model on seasons it hasn't seen, then writes model.json,
history.csv and backtest.csv to models/<league id>, where the Go tool finds them by itself.

Without --league it rebuilds the default model embedded in the tool: 12 teams,
superflex, half PPR, tight end premium, 6-point passing touchdowns and points
for first downs. --league also accepts a saved Sleeper league JSON file.

Re-run once a year, or when scoring or lineup slots change.
"""
import argparse, json, os, urllib.request, warnings
import numpy as np, pandas as pd
from sklearn.linear_model import LogisticRegression
from sklearn.metrics import brier_score_loss, roc_auc_score
from sklearn.preprocessing import StandardScaler

warnings.filterwarnings("ignore")
HERE = os.path.dirname(os.path.abspath(__file__))
DATA, EMBED = os.path.join(HERE, "data"), os.path.join(HERE, "..", "internal", "outlook")
NFLVERSE = "https://github.com/nflverse/nflverse-data/releases/download/"
FIRST = 2003

# DynastyProcess expert values as they stood just after each season, by commit
# of github.com/dynastyprocess/data. Add one a year, from late January.
SNAPSHOTS = {
    2020: "67a17e63777a357b013d475ea98d283e01f9153f", 2021: "3b24dc4af0e31dbcba2ca3cd3801df7bf07f4ea2",
    2022: "96c360158c4d979647ea2accca372cf4f0db2b31", 2023: "b2a8ac62e54088c7570918b8dafcf5f20862e91f",
    2024: "34197345a39efb2472f0a106ff1213104bb62196", 2025: "40dc643439cca526554bcaedda9a50cbc17c0966",
}
DYNASTYPROCESS = "https://raw.githubusercontent.com/dynastyprocess/data/"
LABELS = {"start1": 1, "start2": 2, "start3": 3, "star123": 3}  # label -> years until it's known
POS = ["QB", "RB", "WR", "TE"]
PEAK = dict(QB=30, RB=25, WR=27, TE=28)  # ages split into "young" and "old" here

# Sleeper scoring keys and the nflverse columns they apply to.
COLUMNS = {
    "pass_yd": ["passing_yards"], "pass_td": ["passing_tds"], "pass_int": ["passing_interceptions"], "pass_fd": ["passing_first_downs"],
    "pass_2pt": ["passing_2pt_conversions"], "pass_att": ["attempts"], "pass_cmp": ["completions"], "pass_sack": ["sacks_suffered"],
    "rush_yd": ["rushing_yards"], "rush_td": ["rushing_tds"], "rush_fd": ["rushing_first_downs"], "rush_2pt": ["rushing_2pt_conversions"],
    "rush_att": ["carries"], "rec": ["receptions"], "rec_yd": ["receiving_yards"], "rec_td": ["receiving_tds"],
    "rec_fd": ["receiving_first_downs"], "rec_2pt": ["receiving_2pt_conversions"],
    "fum_lost": ["sack_fumbles_lost", "rushing_fumbles_lost", "receiving_fumbles_lost"],
}
REC_BONUS = {"bonus_rec_rb": "RB", "bonus_rec_wr": "WR", "bonus_rec_te": "TE"}
SLOTS = {"QB": ["QB"], "RB": ["RB"], "WR": ["WR"], "TE": ["TE"], "WRRB_FLEX": ["RB", "WR"], "REC_FLEX": ["WR", "TE"],
         "FLEX": ["RB", "WR", "TE"], "SUPER_FLEX": POS}  # narrowest first, so flex spots fill last

DEFAULT = {
    "total_rosters": 12,
    "roster_positions": ["QB", "RB", "RB", "WR", "WR", "WR", "TE", "FLEX", "FLEX", "SUPER_FLEX"],
    "scoring_settings": {"pass_yd": .04, "pass_td": 6, "pass_int": -2, "pass_fd": .25, "pass_2pt": 2, "rush_yd": .1, "rush_td": 6, "rush_fd": .5,
                         "rush_2pt": 2, "rec": .5, "rec_yd": .1, "rec_td": 6, "rec_fd": .75, "rec_2pt": 2, "fum_lost": -2, "bonus_rec_te": .5},
}


class League:
    def __init__(self, raw):
        s = {k: v for k, v in raw["scoring_settings"].items() if v}
        self.sleeper = {k: v for k, v in s.items() if k in COLUMNS or k in REC_BONUS}
        self.scoring = {c: v for k, v in s.items() for c in COLUMNS.get(k, [])}
        self.rec_bonus = {REC_BONUS[k]: v for k, v in s.items() if k in REC_BONUS}
        self.teams = raw["total_rosters"]
        self.slots = [p for p in raw["roster_positions"] if p in SLOTS]
        ignored = [k for k in s if k not in self.sleeper and k.split("_")[0] in ("pass", "rush", "rec", "bonus")]
        if ignored:
            print("Scoring the model leaves out:", ", ".join(sorted(ignored)))

    def starters(self, d, season):
        """How many of each position the best lineups use, on average."""
        used = {p: [] for p in POS}
        for y in range(season - 14, season):
            pool = d[(d.season == y) & (d.games >= 8)].sort_values("ppg", ascending=False)
            taken = []
            for slot in SLOTS:
                n = self.teams * self.slots.count(slot)
                if n:
                    free = pool[pool.pos.isin(SLOTS[slot]) & ~pool.index.isin(taken)]
                    taken += list(free.index[:n])
            c = pool.loc[taken].pos.value_counts()
            for p in POS:
                used[p].append(c.get(p, 0))
        return {p: max(1, round(float(np.mean(v)))) for p, v in used.items()}


def read_league(arg):
    if not arg:
        return DEFAULT
    if os.path.exists(arg):
        return json.load(open(arg))
    with urllib.request.urlopen(f"https://api.sleeper.app/v1/league/{arg}") as r:
        raw = json.load(r)
    if not raw:
        raise SystemExit(f"No Sleeper league {arg}")
    return raw


def get(path, refresh=False):
    os.makedirs(DATA, exist_ok=True)
    f = os.path.join(DATA, os.path.basename(path))
    if refresh or not os.path.exists(f):
        urllib.request.urlretrieve(NFLVERSE + path, f)
    return pd.read_csv(f, low_memory=False)


def expert_values(column):
    """Expert value by (gsis_id, season)."""
    def fetch(ref, name, save):
        f = os.path.join(DATA, save)
        os.makedirs(DATA, exist_ok=True)
        if not os.path.exists(f):
            urllib.request.urlretrieve(f"{DYNASTYPROCESS}{ref}/files/{name}", f)
        return pd.read_csv(f, low_memory=False, encoding="utf-8-sig")
    ids = fetch("master", "db_playerids.csv", "db_playerids.csv").dropna(subset=["fantasypros_id", "gsis_id"])
    ids = ids.drop_duplicates("fantasypros_id").set_index("fantasypros_id").gsis_id
    out = {}
    for season, sha in SNAPSHOTS.items():
        v = fetch(sha, "values-players.csv", f"values_{season}.csv")
        gsis = pd.to_numeric(v.fp_id, errors="coerce").map(ids)
        out.update({(g, season): x for g, x in zip(gsis, v[column]) if isinstance(g, str)})
    return out


def load(season, league):
    d = pd.concat([get(f"stats_player/stats_player_reg_{y}.csv", y == season) for y in range(FIRST, season + 1)], ignore_index=True).copy()
    d["pos"] = d.position.replace({"FB": "RB", "HB": "RB"})
    d = d[d.pos.isin(POS)].drop_duplicates(["player_id", "season"]).copy()
    f = lambda c: d[c].fillna(0)
    d["fp"] = sum(f(c) * w for c, w in league.scoring.items()) + f("receptions") * d.pos.map(league.rec_bonus).fillna(0)
    d["ppg"] = d.fp / d.games

    p = get("players/players.csv", True).drop_duplicates("gsis_id").set_index("gsis_id")
    d["birth"] = d.player_id.map(p.birth_date)
    d["rookie"] = d.player_id.map(p.rookie_season)
    d["pick"] = d.player_id.map(p.draft_pick).fillna(260).clip(1, 260)  # undrafted = 260
    d["age"] = ((pd.to_datetime(d.season.astype(str) + "-12-31") - pd.to_datetime(d.birth)).dt.days / 365.25).fillna(26)
    d["exp"] = (d.season - d.rookie).clip(0, 20)

    d["r"] = d.fp / (d.games + 1.5)  # points per game, pulled down for tiny samples
    d["opp"] = np.where(d.pos == "QB", f("attempts") + f("carries"), f("carries") + f("targets")) / d.games
    d["rush"] = f("rushing_yards") / d.games
    d["tshare"] = f("target_share")
    d["gfrac"] = d.games / d.groupby("season").games.transform("max")

    # A starter season is 8+ games with points per game inside the number of
    # players the league starts at that position; a star season, the top third.
    starters = league.starters(d, season)
    stars = {p: max(1, round(n / 3)) for p, n in starters.items()}
    d["start"], d["star"] = 0, 0
    for (_, pos), x in d[d.games >= 8].groupby(["season", "pos"]):
        x = x.sort_values("ppg", ascending=False)
        d.loc[x.index[:starters[pos]], "start"] = 1
        d.loc[x.index[:stars[pos]], "star"] = 1

    d = d.sort_values(["player_id", "season"])
    at = lambda col, shift: pd.Series(pd.MultiIndex.from_arrays([d.player_id, d.season + shift]).map(
        d.set_index(["player_id", "season"])[col].to_dict()), index=d.index).astype(float).fillna(0)
    d["r_prev"], d["opp_prev"] = at("r", -1), at("opp", -1)
    d["best"] = d.groupby("player_id").r.cummax()
    for h in (1, 2, 3):  # no stats that year counts as "not a starter"
        for c in ("start", "star"):
            d[f"{c}{h}"] = at(c, h).where(d.season + h <= season)
    d["star123"] = d[["star1", "star2", "star3"]].max(axis=1).where(d.star3.notna())
    return d, starters, stars


def features(d, pos):
    """Keep in step with features() in internal/outlook/outlook.go."""
    cap = np.log(261 / d.pick)
    o = pd.DataFrame({
        "r": d.r, "r_prev": d.r_prev, "best": d.best,
        "first_year": (d.exp == 0) * 1.0, "second_year": (d.exp == 1) * 1.0,
        "opp": d.opp, "opp_growth": np.where(d.exp > 0, d.opp - d.opp_prev, 0), "gfrac": d.gfrac,
        "young": (PEAK[pos] - d.age).clip(lower=0), "old": (d.age - PEAK[pos]).clip(lower=0),
        "capital": cap, "capital_early": cap * (d.exp <= 2)})
    o["last"] = d.rush if pos == "QB" else d.tshare
    return o


class Logit:
    def __init__(self, x, y, c=.1):
        self.s = StandardScaler().fit(x)
        self.m = LogisticRegression(C=c, max_iter=3000).fit(self.s.transform(x), y)

    def __call__(self, x):
        return self.m.predict_proba(self.s.transform(x))[:, 1]

    def export(self, names):
        w = self.m.coef_[0] / self.s.scale_
        return {"intercept": float(self.m.intercept_[0] - (w * self.s.mean_).sum()), "weights": dict(zip(names, map(float, w)))}


def score(y, p):
    y, p = np.array(y), np.array(p)
    return f"AUC {roc_auc_score(y, p):.3f}  skill {1 - brier_score_loss(y, p) / brier_score_loss(y, np.full(len(y), y.mean())):.3f}"


def backtest(d, season, starters):
    print("\nTested only on later seasons than it trained on (starter next year):")
    allp = []
    for pos in POS:
        e = d[(d.pos == pos) & d.start1.notna() & (d.season > FIRST)]
        y, m, b = [], [], []
        for t in range(2014, season):
            tr, te = e[e.season < t], e[e.season == t]
            y += list(te.start1); m += list(Logit(features(tr, pos), tr.start1)(features(te, pos)))
            b += list(Logit(tr[["r"]], tr.start1, 1)(te[["r"]]))
            if t == season - 1:
                x = te.assign(p=m[-len(te):], base=b[-len(te):]); allp.append(x)
        print(f"  {pos}  n={len(y):4d}  model {score(y, m)}   last year's scoring only {score(y, b)}")
        cal = pd.DataFrame(dict(y=y, p=m)); cal["bin"] = pd.cut(cal.p, [0, .1, .3, .5, .7, .9, 1])
        print("       said -> happened: " + "  ".join(f"{g.p.mean():.0%}->{g.y.mean():.0%} (n={len(g)})" for _, g in cal.groupby("bin", observed=True)))
    x = pd.concat(allp)
    print(f"\nUnseen season, {season - 1} -> {season}: model {score(x.start1, x.p)}   last year's scoring only {score(x.start1, x.base)}")
    for pos in POS:
        q, n = x[x.pos == pos], starters[pos]
        print(f"  {pos}: of its top {n}, {int(q.nlargest(n, 'p').start1.sum())} became starters; last year's top {n} gave {int(q.nlargest(n, 'base').start1.sum())}")


def blend_features(p, value):
    """Keep in step with blend() in internal/outlook/outlook.go."""
    p = np.clip(np.asarray(p, float), .001, .999)
    value = np.asarray(value, float)
    return pd.DataFrame({"model": np.log(p / (1 - p)), "log_value": np.log1p(value), "value": value / 1000})


def blends(d, season, column):
    """Learns how much to trust the model and how much the experts."""
    values = expert_values(column)
    seen = d[d.season.isin(SNAPSHOTS)].copy()
    seen["value"] = [values.get(k, 0) for k in zip(seen.player_id, seen.season)]  # unranked = 0
    print("\nBlending in expert values (each season scored by a blend fitted on the others):")
    out, past = {p: {} for p in POS}, []
    for lab, h in LABELS.items():
        for pos in POS:
            e = seen[(seen.pos == pos) & seen[lab].notna()].copy()
            for t in e.season.unique():  # the model's honest forecast: trained only on what was known then
                tr = d[(d.pos == pos) & (d.season > FIRST) & (d.season <= t - h) & d[lab].notna()]
                i = e.season == t
                e.loc[i, "p"] = Logit(features(tr, pos), tr[lab])(features(e[i], pos))
            x, only = blend_features(e.p, e.value), ["log_value", "value"]
            both, experts = np.zeros(len(e)), np.zeros(len(e))
            for t in e.season.unique():
                i = (e.season == t).values
                both[i] = Logit(x[~i], e[lab][~i], 1)(x[i])
                experts[i] = Logit(x.loc[~i, only], e[lab][~i], 1)(x.loc[i, only])
            print(f"  {lab:8s}{pos}  n={len(e):4d}  model {score(e[lab], e.p)}   experts {score(e[lab], experts)}   blend {score(e[lab], both)}")
            out[pos][lab] = Logit(x, e[lab], 1)
            if lab == "start1":
                past.append(pd.DataFrame({"season": e.season + 1, "gsis_id": e.player_id, "name": e.player_display_name, "pos": pos,
                                          "next_year": both.round(4), "starter": e[lab].astype(int)}))
    return out, pd.concat(past).sort_values(["season", "gsis_id"])


def rookies(d, season):
    dp = get("draft_picks/draft_picks.csv", True)
    dp = dp[(dp.season > FIRST) & (dp.season <= season - 2) & dp.position.isin(POS)].copy()
    look = d.set_index(["player_id", "season"])
    for c in ("start", "star"):
        t = look[c].to_dict()
        dp[c] = [max(t.get((i, y + k), 0) for k in range(3)) for i, y in zip(dp.gsis_id, dp.season)]
    dp["cap"] = np.log(261 / dp.pick.clip(1, 260))
    out = {}
    print("\nRookies, at least one starter season in the first three (tested on 2015+ drafts):")
    for pos in POS:
        e = dp[dp.position == pos]
        y, p = [], []
        for t in range(2015, season - 1):
            tr, te = e[e.season <= t - 3], e[e.season == t]
            y += list(te.start); p += list(Logit(tr[["cap"]], tr.start, 1)(te[["cap"]]))
        final = {c: Logit(e[["cap"]], e[c], 1) for c in ("start", "star")}
        at = {k: final["start"](pd.DataFrame({"cap": [np.log(261 / k)]}))[0] for k in (5, 20, 48, 80, 170)}
        print(f"  {pos}  {score(y, p)}   " + "  ".join(f"pick {k}: {v:.0%}" for k, v in at.items()))
        out[pos] = {c: m.export(["capital"]) for c, m in final.items()}
    return out


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--season", type=int, required=True, help="the season in progress or just finished")
    ap.add_argument("--league", help="Sleeper league ID, or a saved league JSON file")
    ap.add_argument("--out", help="output folder (default: models/<league id>)")
    a = ap.parse_args()
    season, raw = a.season, read_league(a.league)
    out = a.out or (os.path.join(HERE, "..", "models", str(raw["league_id"])) if a.league else EMBED)
    os.makedirs(out, exist_ok=True)
    league = League(raw)
    d, starters, stars = load(season, league)
    print("Starters per week across the league:", starters)
    backtest(d, season, starters)
    model = {"season": season, "teams": league.teams, "slots": league.slots, "starters": starters, "stars": stars, "peak": PEAK,
             "sleeper_scoring": league.sleeper, "scoring": league.scoring, "rec_bonus": league.rec_bonus, "positions": {}, "rookies": rookies(d, season)}
    column = "value_2qb" if league.slots.count("QB") + league.slots.count("SUPER_FLEX") > 1 else "value_1qb"
    blend, past = blends(d, season, column)
    past.to_csv(os.path.join(out, "backtest.csv"), index=False)  # for the website's report card
    model["blend"] = {p: {k: m.export(["model", "log_value", "value"]) for k, m in b.items()} for p, b in blend.items()}
    now = d[d.season == season].copy()
    now["value"] = np.random.default_rng(1).integers(0, 10, len(now)) * 1000.0  # only used to test the Go port
    for pos in POS:
        model["positions"][pos] = {}
        i = now.pos == pos
        for lab in LABELS:
            e = d[(d.pos == pos) & d[lab].notna() & (d.season > FIRST)]
            x = features(e, pos)
            m = Logit(x, e[lab])
            model["positions"][pos][lab] = m.export(list(x.columns))
            now.loc[i, "p_" + lab] = m(features(now[i], pos))
            now.loc[i, "b_" + lab] = blend[pos][lab](blend_features(now.loc[i, "p_" + lab], now.loc[i, "value"]))
    json.dump(model, open(os.path.join(out, "model.json"), "w"), indent=1)

    # What the Go tool can't get from the current season's file: career history.
    past = d[d.season < season].sort_values("season").groupby("player_id").tail(1).set_index("player_id")
    last = d[d.season == season - 1].set_index("player_id")
    ids = sorted(set(d[d.season >= season - 1].player_id))
    meta = d.drop_duplicates("player_id", keep="last").set_index("player_id")
    h = pd.DataFrame({"gsis_id": ids})
    h["rookie"] = h.gsis_id.map(meta.rookie).astype(int); h["birth"] = h.gsis_id.map(meta.birth); h["pick"] = h.gsis_id.map(meta.pick).astype(int)
    h["r_prev"] = h.gsis_id.map(last.r).fillna(0).round(4); h["opp_prev"] = h.gsis_id.map(last.opp).fillna(0).round(4)
    h["best"] = h.gsis_id.map(past.best).fillna(0).round(4)
    h.to_csv(os.path.join(out, "history.csv"), index=False)

    print("\nWrote", os.path.normpath(out))
    if out != EMBED:
        return

    # Go must reproduce these (see outlook_test.go).
    s = now[now.games >= 4].groupby("pos").sample(6, random_state=1)
    cols = ["player_id", "p_start1", "p_start2", "p_start3", "p_star123", "value", "b_start1", "b_start2", "b_start3", "b_star123"]
    os.makedirs(os.path.join(out, "testdata"), exist_ok=True)
    raw = pd.read_csv(os.path.join(DATA, f"stats_player_reg_{season}.csv"), low_memory=False)
    keep = ["player_id", "player_display_name", "position", "games", "attempts", "carries", "targets", "target_share", "receptions", "rushing_yards", *league.scoring]
    raw = raw[raw.player_id.isin(s.player_id) | (raw.games == raw.games.max()) & (raw.position == "QB")][list(dict.fromkeys(keep))]
    raw.to_csv(os.path.join(out, "testdata", "stats.csv"), index=False)
    s[cols].round(6).to_csv(os.path.join(out, "testdata", "want.csv"), index=False)


main()
