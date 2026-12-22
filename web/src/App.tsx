import { createMemo, Errored, Loading } from "solid-js";
import { getLeagues } from "./api";
import { Router } from "./router";

function LeagueName() {
  const leagues = createMemo(() => getLeagues());
  return <>{leagues()[0]?.name.trim() || "Fantasy dashboard"}</>;
}

export function App() {
  return (
    <Router>
      {(props) => (
        <>
          <header class="top">
            <div class="wrap">
              <div class="league">
                <Errored fallback="Fantasy dashboard">
                  <Loading fallback={"\u00a0"}>
                    <LeagueName />
                  </Loading>
                </Errored>
              </div>
              <nav aria-label="Main">
                <a href="/">This week</a>
                <a href="/market">Market</a>
                <a href="/league">League</a>
                <a href="/trade">Trade</a>
                <a href="/draft">Draft</a>
              </nav>
            </div>
          </header>
          <main class="wrap">{props.children}</main>
        </>
      )}
    </Router>
  );
}
