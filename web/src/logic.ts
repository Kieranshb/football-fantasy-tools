import type { Asset, Lineup, Pick, Starter, TeamHistory } from "./api.ts";

export type Swap = { start: Starter; sit?: Starter; gain: number };

/**
 * Pairs each player to start with one to sit, by position where possible. The
 * gains add up to the whole improvement however they're paired.
 */
export function swaps(rep: Lineup): Swap[] {
  const starts = [...(rep.start ?? [])].sort((a, b) => b.score - a.score);
  const sits = [...(rep.sit ?? [])].sort((a, b) => a.score - b.score);
  const pairs = new Map<Starter, Starter | undefined>();
  const take = (match: (s: Starter) => boolean) => {
    const i = sits.findIndex(match);
    return i < 0 ? undefined : sits.splice(i, 1)[0];
  };
  for (const s of starts) pairs.set(s, take((x) => x.pos === s.pos));
  for (const s of starts) if (!pairs.get(s)) pairs.set(s, take(() => true));
  return starts
    .map((start) => {
      const sit = pairs.get(start);
      return { start, sit, gain: start.score - (sit?.score ?? 0) };
    })
    .sort((a, b) => b.gain - a.gain);
}

/** The slot a player is in now, if the best lineup moves him to another. */
export function movedFrom(rep: Lineup, slot: string, id: string): string | undefined {
  const now = rep.current.find((s) => s.player?.id === id)?.slot;
  return now === slot ? undefined : now;
}

/** What to worry about before starting him. */
export function flags(p: Starter): string[] {
  const out: string[] = [];
  if (p.injury) out.push(p.injury);
  for (const f of p.factors ?? []) {
    if (f.name === "matchup" && f.mult < 0.95) out.push("Tough matchup");
    if (f.name === "weather" && f.mult < 1) out.push(sentence(f.note));
  }
  return out;
}

const slotNames: Record<string, string> = { SUPER_FLEX: "SFLX", REC_FLEX: "RFLX", WRRB_FLEX: "FLEX", IDP_FLEX: "IDP" };
export const slotName = (s: string) => slotNames[s] ?? s;

/** "Bully Ball  (xxPesky)" is a team name and its owner; this is the first. */
export const teamName = (s: string) => s.replace(/\s*\([^()]*\)$/, "").trim() || s;

export const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** Leaves out the address and error a source failed with, which only help in a terminal. */
export const tidyWarning = (s: string) =>
  sentence(s.replace(/\s*\([^(]*GET https?:[\s\S]*\)/, "").replace(/:\s*GET https?:[\s\S]*$/, " is unavailable right now"));

/** The analysis shouts its verdicts for the terminal: "GAP: weak starters". */
export function verdict(s: string): string {
  if (s.startsWith("BIGGEST NEED")) return "Biggest need, now and long term";
  return sentence(s.replace(/^GAP: /, "").replace(/: get younger$/, ""));
}

export function ordinal(n: number): string {
  const teen = n % 100 >= 11 && n % 100 <= 13;
  return n + (teen ? "th" : (["th", "st", "nd", "rd"][n % 10] ?? "th"));
}

/** "Omarion Hampton (LAC) and 2027 2nd". */
export const list = (assets: Asset[]) => assets.map((a) => (a.team ? `${a.name} (${a.team})` : a.name)).join(" and ");

/**
 * Sleeper's picture of an NFL team's logo, by the code it uses for the team.
 * "?retro" skips copies browsers saved before we edited logos: those can be
 * shown but not read, so they'd be blocked.
 */
export const logoURL = (team?: string) =>
  team && /^[A-Z]{2,3}$/.test(team) ? `https://sleepercdn.com/images/team_logos/nfl/${team.toLowerCase()}.png?retro` : undefined;

/** "1.04", or "~2.09" while the playoffs could still move it. */
export const pickName = (p: Pick) =>
  p.slot ? `${p.approx ? "~" : ""}${p.round}.${String(p.slot).padStart(2, "0")}` : ordinal(p.round);

/** Your picks in later drafts, a line per year: "1st, 2nd, 2nd from Bully Ball". */
export function laterPicks(picks: Pick[]): { season: number; text: string }[] {
  const years = [...new Set(picks.map((p) => p.season))].sort();
  return years.map((season) => ({
    season,
    text: picks
      .filter((p) => p.season === season)
      .map((p) => ordinal(p.round) + (p.own ? "" : ` from ${teamName(p.from)}`))
      .join(", "),
  }));
}

/** How far apart the two sides are, as a share of the bigger one. */
export function apart(a: number, b: number): number {
  const most = Math.max(a, b);
  return most > 0 ? Math.abs(a - b) / most : 0;
}

/** Sleeper's photo of a player. Team defenses have a code for an ID, and no photo. */
export const photoURL = (id: string) => (/^\d+$/.test(id) ? `https://sleepercdn.com/content/nfl/players/thumb/${id}.jpg` : undefined);

const DAY = 86_400_000;
const OFFSEASON = 40; // days without data that end a season
const GAP = 3; // how wide to draw it, in weeks

export type Chart = {
  paths: Map<number, string>;
  ticks: { y: number; label: string }[];
  years: { x: number; label: string }[];
};

/** Lines for every team, broken between seasons, in a w by h box. */
export function chart(teams: TeamHistory[], w: number, h: number): Chart {
  const days = [...new Set(teams.flatMap((t) => t.days.map((d) => d.day)))].sort();
  const seasons: string[][] = [];
  for (const [i, day] of days.entries()) {
    if (i === 0 || (Date.parse(day) - Date.parse(days[i - 1])) / DAY > OFFSEASON) seasons.push([]);
    seasons.at(-1)!.push(day);
  }
  const at = new Map<string, { pos: number; season: number }>();
  let pos = 0;
  for (const [season, ds] of seasons.entries()) {
    for (const d of ds) at.set(d, { pos: pos++, season });
    pos += GAP;
  }
  const last = Math.max(1, pos - GAP - 1);
  const x = (p: number) => (p / last) * w;

  const most = Math.max(1, ...teams.flatMap((t) => t.days.map((d) => d.value)));
  const step = [1, 2, 5, 10, 20, 50, 100].map((k) => k * 1000).find((s) => most / s <= 5) ?? most / 4;
  const top = Math.ceil(most / step) * step;
  const y = (v: number) => h - (v / top) * h;

  const paths = new Map<number, string>();
  for (const t of teams) {
    let season = -1;
    let d = "";
    for (const p of t.days) {
      const a = at.get(p.day)!;
      d += `${a.season === season ? "L" : "M"}${x(a.pos).toFixed(1)} ${y(p.value).toFixed(1)}`;
      season = a.season;
    }
    paths.set(t.roster_id, d);
  }
  const ticks = [];
  for (let v = 0; v <= top; v += step) ticks.push({ y: y(v), label: v ? `${Math.round(v / 1000)}k` : "0" });
  const years = seasons.map((ds) => ({
    x: (x(at.get(ds[0])!.pos) + x(at.get(ds.at(-1)!)!.pos)) / 2,
    label: ds[0].slice(0, 4),
  }));
  return { paths, ticks, years };
}
