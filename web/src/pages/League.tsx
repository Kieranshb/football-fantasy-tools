import { createMemo, createSignal, For, Show } from "solid-js";
import { getTeam, getTeams, type TeamHistory } from "../api";
import { chart, ordinal, teamName, verdict } from "../logic";
import { Section } from "../parts";

export function League() {
  return (
    <Section loading="Adding up every team…">
      <Standings />
    </Section>
  );
}

const W = 302;
const H = 172;

function Standings() {
  const teams = createMemo(() => getTeams());
  const [picked, setPicked] = createSignal<number>();
  const now = (t: TeamHistory) => t.days[t.days.length - 1];
  const ranked = createMemo(() => teams().filter((t) => t.days.length).sort((a, b) => now(a).rank - now(b).rank));
  const mine = createMemo(() => ranked().find((t) => t.mine));
  const shown = createMemo(() => ranked().find((t) => t.roster_id === picked()) ?? mine() ?? ranked()[0]);
  const lines = createMemo(() => chart(ranked(), W, H));
  const label = (t: TeamHistory) => teamName(t.team) + (t.mine ? " (you)" : "");
  return (
    <Show when={shown()} fallback={<h1>No team values yet</h1>}>
      {(sel) => (
        <>
          <section>
            <h1>
              <Show when={mine()} fallback="How the league stacks up">
                {(m) => (
                  <>
                    You're {ordinal(now(m()).rank)} of {ranked().length} on value
                  </>
                )}
              </Show>
            </h1>
            <p class="muted">Expert dynasty values for players only. Draft picks aren't counted.</p>
          </section>
          <div class="columns">
            <div class="stack">
              <section>
                <h2>Team value over time</h2>
                <div class="panel chart">
                  <div class="chart-name">{label(sel())}</div>
                  <svg viewBox="0 0 340 210" role="img" aria-label={`Every team's value by season, with ${label(sel())} highlighted`}>
                    <g transform="translate(34 14)">
                      <For each={lines().ticks}>
                        {(t) => (
                          <>
                            <line class="grid" x1="0" x2={W} y1={t.y} y2={t.y} />
                            <text x="-6" y={t.y + 4} text-anchor="end">
                              {t.label}
                            </text>
                          </>
                        )}
                      </For>
                      <For each={lines().years}>
                        {(y) => (
                          <text x={y.x} y={H + 18} text-anchor="middle">
                            {y.label}
                          </text>
                        )}
                      </For>
                      <For each={ranked()}>{(t) => <path class="line" d={lines().paths.get(t.roster_id)} />}</For>
                      <path class="line picked" d={lines().paths.get(sel().roster_id)} />
                    </g>
                  </svg>
                </div>
              </section>
              <section>
                <h2>Your rank by position</h2>
                <Section loading="Ranking your positions…">
                  <Positions />
                </Section>
              </section>
            </div>
            <section>
              <h2>Teams by value</h2>
              <ul class="panel teams">
                <For each={ranked()}>
                  {(t) => (
                    <li>
                      <button
                        type="button"
                        aria-pressed={t.roster_id === sel().roster_id ? "true" : "false"}
                        class={{ mine: t.mine }}
                        onClick={() => setPicked(t.roster_id)}
                      >
                        <span class="rank">{now(t).rank}</span>
                        <span class="grow">{label(t)}</span>
                        <span class="num small">{now(t).value.toLocaleString()}</span>
                      </button>
                    </li>
                  )}
                </For>
              </ul>
              <p class="note">Choose a team to highlight it on the chart.</p>
            </section>
          </div>
        </>
      )}
    </Show>
  );
}

function Positions() {
  const team = createMemo(() => getTeam());
  const tone = (rank: number) => {
    const third = team().gaps.teams / 3;
    return ["num", { good: rank <= third, bad: rank > 2 * third }];
  };
  return (
    <div class="panel">
      <table>
        <thead>
          <tr>
            <th scope="col">Position</th>
            <th scope="col">Now</th>
            <th scope="col">Depth</th>
            <th scope="col">Dynasty</th>
          </tr>
        </thead>
        <tbody>
          <For each={team().gaps.positions}>
            {(p) => (
              <tr>
                <th scope="row">
                  <div class="name">{p.pos}</div>
                  <div class="note">{verdict(p.verdict)}</div>
                </th>
                <td class={tone(p.now_rank)}>{p.now_rank}</td>
                <td class={tone(p.depth_rank)}>{p.depth_rank}</td>
                <td class={tone(p.dynasty_rank)}>{p.dynasty_rank}</td>
              </tr>
            )}
          </For>
        </tbody>
      </table>
    </div>
  );
}
