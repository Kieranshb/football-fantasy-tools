import assert from "node:assert/strict";
import { test } from "node:test";
import { isDark } from "./retro.ts";

test("only dark logos get an outline, ignoring the see-through parts", () => {
  const black = [0, 0, 0, 255];
  const white = [255, 255, 255, 255];
  const clear = [0, 0, 0, 0];
  const red = [200, 16, 46, 255];
  assert.equal(isDark([...black, ...black, ...white]), true);
  assert.equal(isDark([...black, ...white]), false);
  assert.equal(isDark([...red, ...red, ...white]), false);
  assert.equal(isDark([...white, ...clear, ...clear]), false);
  assert.equal(isDark(clear), false);
});
