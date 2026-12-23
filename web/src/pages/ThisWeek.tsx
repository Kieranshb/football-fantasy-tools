import { createMemo, For, Show } from "solid-js";
import { getLineup, getTeam, type Slot } from "../api";
import { flags, movedFrom, slotName, swaps } from "../logic";
import { Face, Section, Warnings } from "../parts";

export function ThisWeek() {
  return (
    <Section loading="Working out your best lineup…">
      <Lineup />
    </Section>
  );
}

const kickoff = new Intl.DateTimeFormat(undefined, { weekday: "short", hour: "numeric", minute: "2-digit" });
const when = (iso: string) => {
  const t = new Date(iso);
  return t.getFullYear() > 2000 ? kickoff.format(t).replace(/\s/g, "\u00a0") : ""; // Go sends year 1 when it doesn't know
};
const numbers = ["No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten"];

function Lineup() {
  const rep = createMemo(() => getLineup());
  const changes = createMemo(() => swaps(rep()));
  const gain = () => rep().optimal_total - rep().current_total;
  const isNew = (id: string) => (rep().start ?? []).some((p) => p.id === id);
  const headline = () => {
    const n = changes().length;
    if (n === 0) return "Your lineup is set";
    return `${numbers[n] ?? n} ${n === 1 ? "swap adds" : "swaps add"} ${gain().toFixed(1)} points`;
  };
  return (
    <>
      <section class="lead">
        <div>
          <h1>{headline()}</h1>
          <p class="muted">
            Week {rep().week}. Projected {rep().optimal_total.toFixed(1)}
            <Show when={changes().length}>, up from {rep().current_total.toFixed(1)} as set now</Show>.
          </p>
          <Warnings list={rep().warnings} />
        </div>
        <Show when={changes().length}>
          <a class="main-button" href={`https://sleeper.com/leagues/${rep().league_id}`} target="_blank" rel="noreferrer">
            Set it in Sleeper
          </a>
        </Show>
      </section>
      <div class="columns">
        <div class="stack">
          <Show when={changes().length}>
            <section>
              <h2>Swaps</h2>
              <ul class="panel">
                <For each={changes()}>
                  {(s) => (
                    <li class="row">
                      <Face id={s.start.id} team={s.start.team} />
                      <div class="grow">
                        <div class="name">
                          Start {s.start.name} <span class="plain">{s.start.team}</span>
                        </div>
                        <div class="note">
                          {s.sit ? `Sit ${s.sit.name}${s.sit.team && `, ${s.sit.team}`}` : "Fills an empty slot"}
                          {s.sit?.injury ? ` (${s.sit.injury.toLowerCase()})` : ""}
                        </div>
                      </div>
                      <div class="num good">
                        {s.gain < 0 ? "-" : "+"}
                        {Math.abs(s.gain).toFixed(1)}
                      </div>
                    </li>
                  )}
                </For>
              </ul>
            </section>
          </Show>
          <section>
            <h2>Worth picking up</h2>
            <Section loading="Looking through free agents…">
              <Pickups />
            </Section>
          </section>
        </div>
        <section>
          <h2>Best lineup</h2>
          <ul class="panel">
            <For each={rep().optimal}>
              {(s) => <Spot slot={s} isNew={isNew(s.player?.id ?? "")} from={s.player ? movedFrom(rep(), s.slot, s.player.id) : undefined} />}
            </For>
          </ul>
        </section>
      </div>
    </>
  );
}

function Spot(props: { slot: Slot; isNew: boolean; from?: string }) {
  return (
    <li class="row">
      <div class="slot">{slotName(props.slot.slot)}</div>
      <Show when={props.slot.player} fallback={<div class="grow warn">Nobody eligible</div>}>
        {(p) => (
          <>
            <Face id={p().id} team={p().team} />
            <div class="grow">
              <div class="name">
                {p().name}
                <Show when={props.isNew}>
                  {" "}
                  <span class="new">New</span>
                </Show>
              </div>
              <div class="note">
                {[p().opp ? `${p().team} v ${p().opp}` : `${p().team} on bye`, p().locked ? "locked" : when(p().kickoff)].filter(Boolean).join(", ")}
              </div>
              <Show when={flags(p()).length}>
                <div class="warn">{flags(p()).join(". ")}</div>
              </Show>
              <Show when={props.from}>{(from) => <div class="note">Move from {slotName(from())}</div>}</Show>
            </div>
            <div class="num">{p().score.toFixed(1)}</div>
          </>
        )}
      </Show>
    </li>
  );
}

function Pickups() {
  const team = createMemo(() => getTeam());
  const rows = createMemo(() => {
    const { start_now, stashes } = team().adds;
    return [
      ...(start_now ?? []).map((p) => ({ p, note: "Would improve this week's lineup", value: `+${p.lineup_gain.toFixed(1)} pts` })),
      ...(stashes ?? []).map((p) => ({ p, note: `Stash: ${(p.why ?? []).join(", ")}`, value: `${Math.round(p.stash_score)} / 100` })),
    ];
  });
  return (
    <ul class="panel">
      <For each={rows()} fallback={<li class="row muted">Nobody better than what you have.</li>}>
        {(r) => (
          <li class="row">
            <Face id={r.p.id} team={r.p.team} />
            <div class="grow">
              <div class="name">
                {r.p.name} <span class="plain">{[r.p.pos, r.p.team].filter(Boolean).join(", ")}</span>
              </div>
              <div class="note">{r.note}</div>
            </div>
            <div class="num small">{r.value}</div>
          </li>
        )}
      </For>
    </ul>
  );
}
