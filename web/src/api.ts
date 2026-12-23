// The parts of the Go server's JSON that the dashboard uses.

export type Factor = { name: string; mult: number; note: string };

export type Starter = {
  id: string;
  name: string;
  pos: string;
  team: string;
  opp: string;
  kickoff: string;
  score: number;
  factors: Factor[] | null;
  locked: boolean;
  injury?: string;
};

export type Slot = { slot: string; player: Starter | null };

export type Lineup = {
  league: string;
  league_id: string;
  week: number;
  optimal: Slot[];
  current: Slot[];
  optimal_total: number;
  current_total: number;
  start: Starter[] | null;
  sit: Starter[] | null;
  warnings?: string[];
};

export type Pickup = {
  id: string;
  name: string;
  pos: string;
  team: string;
  lineup_gain: number;
  stash_score: number;
  why: string[] | null;
};

export type Position = {
  pos: string;
  now_rank: number;
  depth_rank: number;
  dynasty_rank: number;
  verdict: string;
};

export type Prospect = {
  name: string;
  pos: string;
  school: string;
  nfl_projection: string;
  best: number;
  worst: number;
  status?: string;
  rank: number;
  need: boolean;
  starter_odds?: number;
};

export type Pick = {
  season: number;
  round: number;
  slot?: number;
  overall?: number;
  approx?: boolean;
  from: string;
  owner: string;
  mine: boolean;
  own: boolean;
  targets?: Prospect[];
};

export type Draft = {
  season: number;
  mine: Pick[] | null;
  first_round: Pick[] | null;
  later: Pick[] | null;
  needs: Position[] | null;
  board: Prospect[] | null;
};

export type Team = {
  gaps: { teams: number; positions: Position[] };
  adds: { start_now: Pickup[] | null; stashes: Pickup[] | null };
  draft: Draft;
  warnings?: string[];
};

export type Mover = {
  id: string;
  name: string;
  pos: string;
  team: string;
  now: number;
  change: number;
  status: "mine" | "free agent" | "taken";
  owner?: string;
};

export type Movers = { from: string; to: string; risers: Mover[]; fallers: Mover[] };

export type TeamHistory = {
  roster_id: number;
  team: string;
  mine: boolean;
  days: { day: string; value: number; rank: number }[];
};

export type Asset = { id: string; name: string; pos: string; team?: string; pick: boolean };

export type Trade = {
  with: string;
  give: Asset[];
  get: Asset[];
  give_value: number;
  get_value: number;
  my_gain: number;
  verdict: string;
  caution?: string;
};

export type Trades = { judged?: Trade; ideas?: Trade[]; warnings?: string[] };

async function load<T>(path: string, params: Record<string, string | number> = {}): Promise<T> {
  const query = new URLSearchParams(Object.entries(params).map(([k, v]) => [k, String(v)]));
  let res: Response;
  try {
    res = await fetch(`/api/${path}?${query}`);
  } catch {
    throw new Error("Can't reach the server. Check that it's running.");
  }
  const body = await res.json().catch(() => null);
  if (!res.ok || body === null) throw new Error(body?.error ?? `The server answered with an error (${res.status}).`);
  return body;
}

export const getLeagues = () => load<{ name: string }[]>("leagues");
export const getLineup = () => load<Lineup>("lineup");
export const getTeam = () => load<Team>("team", { limit: 3 });
export const getMovers = (days: number) => load<Movers>("movers", { days, limit: 10 });
export const getTeams = () => load<TeamHistory[]>("teams");
export const getTradeIdeas = () => load<Trades>("trade", { limit: 5 });
export const judgeTrade = (give: string, get: string) => load<Trades>("trade", { give, get });
