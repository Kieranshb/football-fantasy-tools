import { render } from "@solidjs/web";
import "@fontsource/press-start-2p/latin-400.css";
import "@fontsource/vt323/latin-400.css";
import "./app.css";
import { App } from "./App";

render(() => <App />, document.getElementById("app")!);
