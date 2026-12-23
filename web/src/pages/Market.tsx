import { createMemo, createSignal, For, isPending } from "solid-js";
import { getMovers, type Mover } from "../api";
import { teamName } from "../logic";
import { Choice, Face, Section } from "../parts";

type Who = "mine" | "all";
const SHOWN = 8;

export function Market() {
  const [days, setDays] = createSignal(30);
  const [who, setWho] = createSignal<Who>("mine");
  return (
    <>
      <section>
        <h1>Who's gaining and losing value</h1>
      </section>
      <div class="filters">
        <Choice
          label="Whose players"
          options={[
            { value: "mine" as Who, label: "Mine" },
            { value: "all" as Who, label: "Everyone" },
          ]}
          value={who()}
          onPick={setWho}
        />
        <Choice label="Period" options={[7, 30, 90].map((d) => ({ value: d, label: `${d} days` }))} value={days()} onPick={setDays} />
      </div>
      <Section loading="Comparing values…">
        <Movers days={days()} who={who()} />
      </Section>
    </>
  );
}

const short = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", timeZone: "UTC" });
const day = (iso: string) => (iso ? short.format(new Date(iso)) : "");

function Movers(props: { days: number; who: Who }) {
  const data = createMemo(() => getMovers(props.days));
  const pick = (list: Mover[]) => list.filter((m) => props.who === "all" || m.status === "mine").slice(0, SHOWN);
  return (
    <div class={{ stack: true, updating: isPending(() => data()) }}>
      <p class="muted">
        Expert dynasty values, {day(data().from)} to {day(data().to)}. The Trade page uses market prices, so its numbers differ.
      </p>
      <div class="columns">
        <List title="Rising" list={pick(data().risers)} owners={props.who === "all"} />
        <List title="Falling" list={pick(data().fallers)} owners={props.who === "all"} />
      </div>
    </div>
  );
}

function List(props: { title: string; list: Mover[]; owners: boolean }) {
  const owner = (m: Mover) => (m.status === "mine" ? "Yours" : m.status === "taken" ? teamName(m.owner ?? "") : "Free agent");
  return (
    <section>
      <h2>{props.title}</h2>
      <ul class="panel">
        <For each={props.list} fallback={<li class="row muted">Nobody in this period.</li>}>
          {(m) => (
            <li class="row">
              <Face id={m.id} team={m.team} />
              <div class="grow">
                <div class="name">{m.name}</div>
                <div class="note">{[m.pos, m.team, props.owners && owner(m)].filter(Boolean).join(", ")}</div>
              </div>
              <div class="right">
                <div class={["num", m.change > 0 ? "good" : "bad"]}>
                  {m.change > 0 ? "+" : "-"}
                  {Math.abs(m.change).toLocaleString()}
                </div>
                <div class="note">now {m.now.toLocaleString()}</div>
              </div>
            </li>
          )}
        </For>
      </ul>
    </section>
  );
}
