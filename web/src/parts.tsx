import { type Element, Errored, For, Loading, Show } from "solid-js";
import { sentence, tidyWarning } from "./logic";

/** Shows a message while its contents load, and a way to retry if they can't. */
export function Section(props: { loading: string; children: Element }) {
  return (
    <Errored
      fallback={(err, reset) => (
        <div class="problem" role="alert">
          <p>{message(err())}</p>
          <button type="button" class="main-button" onClick={reset}>
            Try again
          </button>
        </div>
      )}
    >
      <Loading fallback={<p class="muted" role="status">{props.loading}</p>}>{props.children}</Loading>
    </Errored>
  );
}

const message = (err: unknown) => (err instanceof Error ? sentence(err.message) : "Something went wrong.");

export function Warnings(props: { list?: string[] }) {
  return (
    <Show when={props.list?.length}>
      <ul class="warnings">
        <For each={props.list}>{(w) => <li>{tidyWarning(w)}</li>}</For>
      </ul>
    </Show>
  );
}

export function Choice<T extends string | number>(props: {
  label: string;
  options: { value: T; label: string }[];
  value: T;
  onPick: (v: T) => void;
  wrap?: boolean;
}) {
  return (
    <div class={["choice", { wrapping: !!props.wrap }]} role="group" aria-label={props.label}>
      <For each={props.options}>
        {(o) => (
          <button type="button" aria-pressed={props.value === o.value ? "true" : "false"} onClick={() => props.onPick(o.value)}>
            {o.label}
          </button>
        )}
      </For>
    </div>
  );
}
