import { createMemo, createSignal, For, Show } from "solid-js";
import { getTeam, type Pick, type Prospect } from "../api";
import { laterPicks, ordinal, pickName, teamName } from "../logic";
import { Choice, Section } from "../parts";

export function Draft() {
  return (
    <Section loading="Scouting the rookies...">
      <Plan />
    </Section>
  );
}

const TOP = 12;

function Plan() {
  const team = createMemo(() => getTeam());
  const draft = () => team().draft;
  const picks = () => draft().mine ?? [];
  const [chosen, setChosen] = createSignal(0);
  const pick = () => picks()[chosen()];
  const headline = () => {
    const first = picks()[0];
    if (!first) return `You have no picks in ${draft().season}`;
    if (!first.overall) return `Your ${draft().season} rookie draft`;
    return `You pick ${first.approx ? "around " : ""}${ordinal(first.overall)} in ${draft().season}`;
  };
  const needs = () => (draft().needs ?? []).map((n) => n.pos).join(" and ");
  return (
    <>
      <section>
        <h1>{headline()}</h1>
        <p class="muted">
          {needs() ? `You need ${needs()}, so those rookies are marked.` : "No clear needs, so take the best player."} The percentage is a
          rookie's chance of a starter season within three years, based on position and projected NFL draft round.
        </p>
      </section>
      <div class="columns">
        <div class="stack">
          <Show when={pick()}>
            {(p) => (
              <section>
                <h2>Rookies for your picks</h2>
                <div class="stack tight">
                  <Choice
                    wrap
                    label="Your picks"
                    options={picks().map((x, i) => ({ value: i, label: pickName(x) }))}
                    value={chosen()}
                    onPick={setChosen}
                  />
                  <Show when={!p().own}>
                    <p class="note">This pick came from {teamName(p().from)}.</p>
                  </Show>
                  <ul class="panel">
                    <For each={p().targets ?? []} fallback={<li class="row muted">The board doesn't go this deep.</li>}>
                      {(t) => <Rookie rookie={t} slip={t.rank < (p().overall ?? 0)} />}
                    </For>
                  </ul>
                </div>
              </section>
            )}
          </Show>
          <Show when={(draft().later ?? []).length}>
            <section>
              <h2>Your later picks</h2>
              <ul class="panel">
                <For each={laterPicks(draft().later ?? [])}>
                  {(y) => (
                    <li class="row">
                      <div class="name">{y.season}</div>
                      <div class="grow">{y.text}</div>
                    </li>
                  )}
                </For>
              </ul>
            </section>
          </Show>
          <FirstRound picks={draft().first_round ?? []} />
        </div>
        <Board rookies={draft().board ?? []} />
      </div>
    </>
  );
}

function Rookie(props: { rookie: Prospect; slip?: boolean }) {
  const r = () => props.rookie;
  return (
    <li class="row">
      <div class="slot">{r().rank}</div>
      <div class="grow">
        <div class="name">
          {r().name}
          <Show when={r().need}>
            {" "}
            <span class="new">Need</span>
          </Show>
        </div>
        <div class="note">{[r().pos, r().school, r().nfl_projection].filter(Boolean).join(", ")}</div>
        <Show when={r().status}>{(s) => <div class="warn">{s()}</div>}</Show>
        <Show when={props.slip}>
          <div class="warn">Would have to slip to you</div>
        </Show>
      </div>
      <div class="num">{r().starter_odds ? `${Math.round(100 * r().starter_odds!)}%` : "-"}</div>
    </li>
  );
}

function FirstRound(props: { picks: Pick[] }) {
  return (
    <Show when={props.picks.length}>
      <section>
        <h2>Round 1 order</h2>
        <ul class="panel">
          <For each={props.picks}>
            {(p) => (
              <li class="row">
                <div class="slot">{pickName(p)}</div>
                <div class={["grow", { good: p.mine }]}>
                  {teamName(p.owner)}
                  {p.mine ? " (you)" : ""}
                  <Show when={!p.own}>
                    <div class="note">from {teamName(p.from)}</div>
                  </Show>
                </div>
              </li>
            )}
          </For>
        </ul>
        <Show when={props.picks.some((p) => p.approx)}>
          <p class="note">~ could still move with the playoffs.</p>
        </Show>
      </section>
    </Show>
  );
}

function Board(props: { rookies: Prospect[] }) {
  const [pos, setPos] = createSignal("All");
  const [all, setAll] = createSignal(false);
  const matching = createMemo(() => props.rookies.filter((r) => pos() === "All" || r.pos === pos()));
  return (
    <section>
      <h2>Rookie board</h2>
      <div class="stack tight">
        <Choice label="Position" options={["All", "QB", "RB", "WR", "TE"].map((p) => ({ value: p, label: p }))} value={pos()} onPick={setPos} />
        <div class="panel">
          <ul>
            <For each={all() ? matching() : matching().slice(0, TOP)} fallback={<li class="row muted">Nobody on the board.</li>}>
              {(r) => <Rookie rookie={r} />}
            </For>
          </ul>
          <Show when={matching().length > TOP}>
            <button type="button" class="more" onClick={() => setAll(!all())}>
              {all() ? "Show fewer" : `Show all ${matching().length}`}
            </button>
          </Show>
        </div>
        <p class="note">Average rank across three superflex boards from December 2026. It doesn't update by itself.</p>
      </div>
    </section>
  );
}
