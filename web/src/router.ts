import { createRouter } from "@solidjs/router";
import { Draft } from "./pages/Draft";
import { League } from "./pages/League";
import { Market } from "./pages/Market";
import { NotFound } from "./pages/NotFound";
import { ThisWeek } from "./pages/ThisWeek";
import { Trade } from "./pages/Trade";

export const Router = createRouter({
  routes: [
    { path: "/", component: ThisWeek },
    { path: "/market", component: Market },
    { path: "/league", component: League },
    { path: "/trade", component: Trade },
    { path: "/draft", component: Draft },
    { path: "*404", component: NotFound },
  ],
});
