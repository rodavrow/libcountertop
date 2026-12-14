import assert from "node:assert/strict";
import test from "node:test";
import { after } from "../src/Restart.tsx";

test("a restart waits for the device to go down, then to come back", () => {
  const asked = { kind: "asked", since: 0 };
  assert.deepEqual(after(asked, true, 5000), asked, "still up just after the press");
  const down = after(asked, false, 8000);
  assert.deepEqual(down, { kind: "down", since: 8000 });
  assert.deepEqual(after(down, false, 60000), down);
  assert.deepEqual(after(down, true, 70000), { kind: "back" });
});

test("a restart that never happens, or never ends, says so", () => {
  assert.equal(after({ kind: "asked", since: 0 }, true, 61000).kind, "stuck");
  assert.equal(after({ kind: "down", since: 0 }, false, 301000).kind, "stuck");
});

test("nothing moves while idle", () => {
  assert.deepEqual(after({ kind: "idle" }, false, 1000), { kind: "idle" });
});

test("the header button says when a restart is waiting", async () => {
  const { label } = await import("../src/RestartButton.tsx");
  assert.equal(label(true), "Restart to apply changes");
  assert.equal(label(false), "Restart");
});
