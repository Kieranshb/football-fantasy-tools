import { createMemo, createSignal, For, isPending, Show } from "solid-js";
import { getTradeIdeas, judgeTrade, type Asset, type Trade as Deal } from "../api";
import { apart, list, sentence, teamName } from "../logic";
import { Face, Section, Warnings } from "../parts";

export function Trade() {
  return (
    <>
      <Section loading="Looking for fair trades…">
        <Ideas />
      </Section>
      <Check />
      <p class="note">
        Trade values by <a href="https://www.dynastydealer.com">Dynasty Dealer</a>. The Market page uses expert values, so its numbers differ.
      </p>
    </>
  );
}

const signed = (n: number) => (n < 0 ? "-" : "+") + Math.abs(n).toFixed(1);

function Ideas() {
  const rep = createMemo(() => getTradeIdeas());
  const ideas = () => rep().ideas ?? [];
  const [picked, setPicked] = createSignal(0);
  return (
    <>
      <section>
        <h1>{ideas().length ? "Fair trades that help you" : "No fair trades would help right now"}</h1>
        <Warnings list={rep().warnings} />
      </section>
      <Show when={ideas()[picked()]}>
        {(deal) => (
          <div class="columns">
            <section>
              <h2>Ideas</h2>
              <div class="ideas">
                <For each={ideas()}>
                  {(t, i) => (
                    <button type="button" aria-pressed={i() === picked() ? "true" : "false"} onClick={() => setPicked(i())}>
                      <span class="grow">
                        <span class="name">Get {list(t.get)}</span>
                        <span class="note">Give {list(t.give)}</span>
                      </span>
                      <span class="num good">{signed(t.my_gain)}</span>
                    </button>
                  )}
                </For>
              </div>
            </section>
            <section>
              <h2>How it weighs up</h2>
              <Weigh deal={deal()} />
            </section>
          </div>
        )}
      </Show>
    </>
  );
}

function Check() {
  const [give, setGive] = createSignal("");
  const [get, setGet] = createSignal("");
  const [asked, setAsked] = createSignal<{ give: string; get: string }>();
  const submit = (e: SubmitEvent) => {
    e.preventDefault();
    setAsked({ give: give().trim(), get: get().trim() });
  };
  return (
    <div class="columns">
      <section>
        <h2>Check an offer</h2>
        <form onSubmit={submit}>
          <label for="give">You give</label>
          <input id="give" required maxlength="500" autocomplete="off" placeholder="Player, 2027 2nd" value={give()} onInput={(e) => setGive(e.currentTarget.value)} />
          <label for="get">You get</label>
          <input id="get" required maxlength="500" autocomplete="off" placeholder="Player" value={get()} onInput={(e) => setGet(e.currentTarget.value)} />
          <p class="note">Separate names with commas. Picks go by round, like 2027 2nd, or slot, like 2027 1.04.</p>
          <button type="submit" class="main-button">
            Check trade
          </button>
        </form>
      </section>
      <Show when={asked()} keyed>
        {(q) => (
          <section aria-live="polite">
            <h2>The verdict</h2>
            <Section loading="Weighing it up…">
              <Judged give={q.give} get={q.get} />
            </Section>
          </section>
        )}
      </Show>
    </div>
  );
}

function Judged(props: { give: string; get: string }) {
  const rep = createMemo(() => judgeTrade(props.give, props.get));
  return (
    <div class={{ updating: isPending(() => rep()) }}>
      <Show when={rep().judged}>{(deal) => <Weigh deal={deal()} />}</Show>
    </div>
  );
}

function Weigh(props: { deal: Deal }) {
  const share = (v: number) => `${(100 * v) / Math.max(1, props.deal.give_value, props.deal.get_value)}%`;
  return (
    <div class="panel weigh">
      <div>
        <div class={["name", { bad: !props.deal.verdict.startsWith("fair") }]}>{sentence(props.deal.verdict)}</div>
        <div class="note">With {teamName(props.deal.with)}</div>
      </div>
      <Side label="You give" assets={props.deal.give} value={props.deal.give_value} width={share(props.deal.give_value)} />
      <Side label="You get" assets={props.deal.get} value={props.deal.get_value} width={share(props.deal.get_value)} mine />
      <p class="note">
        The sides are {Math.round(100 * apart(props.deal.give_value, props.deal.get_value))}% apart. Values are after the cost of a good free agent.
      </p>
      <div class="row total">
        <span class="grow">Extra starter seasons for you over three years</span>
        <span class={["num", props.deal.my_gain < 0 ? "bad" : "good"]}>{signed(props.deal.my_gain)}</span>
      </div>
      <Show when={props.deal.caution}>{(text) => <p class="warn">{text()}.</p>}</Show>
    </div>
  );
}

function Side(props: { label: string; assets: Asset[]; value: number; width: string; mine?: boolean }) {
  return (
    <div>
      <div class="side">
        <span>{props.label}</span>
        <span class="num small">{Math.round(props.value).toLocaleString()}</span>
      </div>
      <ul>
        <For each={props.assets}>
          {(a) => (
            <li class="asset">
              <Show when={!a.pick}>
                <Face id={a.id} team={a.team} />
              </Show>
              <span class="grow">
                <span class="name">{a.name}</span> <span class="note">{a.pick ? "" : `${a.pos}, ${a.team || "no NFL team"}`}</span>
              </span>
            </li>
          )}
        </For>
      </ul>
      <div class="bar">
        <div class={{ mine: !!props.mine }} style={{ width: props.width }} />
      </div>
    </div>
  );
}
