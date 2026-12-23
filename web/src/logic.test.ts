import assert from "node:assert/strict";
import { test } from "node:test";
import type { Lineup, Pick, Starter, TeamHistory } from "./api.ts";
import { apart, chart, flags, laterPicks, list, logoURL, movedFrom, ordinal, photoURL, pickName, swaps, teamName, tidyWarning, verdict } from "./logic.ts";

const player = (id: string, pos: string, score: number, more: Partial<Starter> = {}): Starter => ({
  id, name: id, pos, score, team: "", opp: "", kickoff: "", factors: null, locked: false, ...more,
});
const lineup = (more: Partial<Lineup>): Lineup => ({
  league: "", league_id: "", week: 1, optimal: [], current: [], optimal_total: 0, current_total: 0, start: null, sit: null, ...more,
});

test("swaps pair by position first, and gains add up", () => {
  const got = swaps(lineup({
    start: [player("te", "TE", 9), player("qb", "QB", 20.9), player("wr", "WR", 7.4)],
    sit: [player("wrBad", "WR", 0), player("wrOk", "WR", 5.4), player("qbOld", "QB", 20.7)],
  }));
  assert.deepEqual(got.map((s) => [s.start.id, s.sit?.id]), [["wr", "wrBad"], ["te", "wrOk"], ["qb", "qbOld"]]);
  assert.ok(Math.abs(got.reduce((t, s) => t + s.gain, 0) - 11.2) < 1e-9);
});

test("swaps cope with an empty slot and with nothing to do", () => {
  assert.deepEqual(swaps(lineup({ start: [player("a", "RB", 5)] })).map((s) => [s.sit, s.gain]), [[undefined, 5]]);
  assert.deepEqual(swaps(lineup({})), []);
});

test("movedFrom only speaks up when the slot changes", () => {
  const rep = lineup({ current: [{ slot: "FLEX", player: player("a", "WR", 5) }, { slot: "WR", player: null }] });
  assert.equal(movedFrom(rep, "WR", "a"), "FLEX");
  assert.equal(movedFrom(rep, "FLEX", "a"), undefined);
  assert.equal(movedFrom(rep, "WR", "new"), undefined);
});

test("flags", () => {
  const p = player("a", "QB", 5, { injury: "Questionable", factors: [
    { name: "matchup", mult: 0.92, note: "tough SF" }, { name: "weather", mult: 0.95, note: "wind 14 mph" }, { name: "vegas", mult: 0.9, note: "" },
  ] });
  assert.deepEqual(flags(p), ["Questionable", "Tough matchup", "Wind 14 mph"]);
});

test("the chart breaks lines between seasons", () => {
  const days = ["2024-12-16", "2024-12-23", "2025-09-08", "2025-09-15"].map((day, i) => ({ day, value: 1000 * (i + 1), rank: 1 }));
  const teams: TeamHistory[] = [{ roster_id: 1, team: "A", mine: true, days }, { roster_id: 2, team: "B", mine: false, days: days.slice(2) }];
  const c = chart(teams, 300, 100);
  assert.equal(c.paths.get(1)!.match(/M/g)!.length, 2);
  assert.equal(c.paths.get(2)!.match(/M/g)!.length, 1);
  assert.deepEqual(c.years.map((y) => y.label), ["2024", "2025"]);
  assert.ok(!JSON.stringify([...c.paths.values()]).includes("NaN"));
  assert.ok(!JSON.stringify([...chart([], 300, 100).paths.values()]).includes("NaN"));
});

test("warnings lose their technical details", () => {
  assert.equal(tidyWarning("weather for CLE@BAL: GET https://x.com/a?b=(1): HTTP 502"), "Weather for CLE@BAL is unavailable right now");
  assert.equal(
    tidyWarning("ESPN schedule unavailable (GET https://x.com: HTTP 500): no Vegas lines, kickoff locks or weather"),
    "ESPN schedule unavailable: no Vegas lines, kickoff locks or weather",
  );
  assert.equal(tidyWarning("matchup data is partial (GET https://x.com/1: HTTP 500\nGET https://x.com/2: HTTP 500)"), "Matchup data is partial");
  assert.equal(tidyWarning("Joe Flacco has no projection this week"), "Joe Flacco has no projection this week");
});

test("draft picks", () => {
  const pick = (more: Partial<Pick>): Pick => ({ season: 2027, round: 1, from: "Me (me)", owner: "Me (me)", mine: true, own: true, ...more });
  assert.equal(pickName(pick({ slot: 4 })), "1.04");
  assert.equal(pickName(pick({ round: 2, slot: 11, approx: true })), "~2.11");
  assert.equal(pickName(pick({ round: 3 })), "3rd");
  assert.deepEqual(laterPicks([pick({ season: 2028 }), pick({ season: 2028, round: 2, own: false, from: "Bully Ball  (xx)" }), pick({ season: 2029 })]), [
    { season: 2028, text: "1st, 2nd from Bully Ball" },
    { season: 2029, text: "1st" },
  ]);
  assert.deepEqual(laterPicks([]), []);
});

test("wording", () => {
  assert.deepEqual([1, 2, 3, 4, 11, 12, 21].map(ordinal), ["1st", "2nd", "3rd", "4th", "11th", "12th", "21st"]);
  assert.equal(teamName("Bully Ball  (xxPesky)"), "Bully Ball");
  assert.equal(teamName("Team 4"), "Team 4");
  assert.equal(verdict("GAP: weak starters"), "Weak starters");
  assert.equal(verdict("good now, little long-term value: get younger"), "Good now, little long-term value");
  assert.equal(apart(3391, 3620).toFixed(2), "0.06");
  assert.equal(apart(0, 0), 0);
});

test("trades say which NFL team a player is on, and logos need a real one", () => {
  const asset = (name: string, team?: string) => ({ id: name, name, pos: "", pick: !team, team });
  assert.equal(list([asset("Omarion Hampton", "LAC"), asset("2027 2nd")]), "Omarion Hampton (LAC) and 2027 2nd");
  assert.equal(logoURL("LAC"), "https://sleepercdn.com/images/team_logos/nfl/lac.png?retro");
  for (const none of [undefined, "", "../x"]) assert.equal(logoURL(none), undefined);
  assert.equal(photoURL("9758"), "https://sleepercdn.com/content/nfl/players/thumb/9758.jpg");
  assert.equal(photoURL("SEA"), undefined);
});
