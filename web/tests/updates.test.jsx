import assert from "node:assert/strict";
import test from "node:test";
import { next } from "../src/Updates.tsx";

const state = (over = {}) => ({ version: "1.0.0", channel: "custom", finding: "current", ...over });

test("a check runs until the device stops checking", () => {
  const checking = { kind: "checking", since: 0 };
  assert.deepEqual(next(checking, state(), 500), checking, "too soon to trust a finished check");
  assert.deepEqual(next(checking, state({ finding: "checking" }), 5000), checking);
  assert.deepEqual(next(checking, state({ finding: "available" }), 5000), { kind: "idle" });
  assert.deepEqual(next(checking, undefined, 5000), checking, "a missed poll changes nothing");
});

test("an install follows the device through its restart", () => {
  const installing = { kind: "installing", version: "1.1.0", since: 0 };
  const progress = state({ installing: { version: "1.1.0", at: 0.5 } });
  assert.deepEqual(next(installing, progress, 20000), installing);
  const restarting = next(installing, undefined, 21000);
  assert.deepEqual(restarting, { kind: "restarting", version: "1.1.0" });
  assert.deepEqual(next(restarting, undefined, 25000), restarting);
  assert.deepEqual(next(restarting, state({ version: "1.1.0" }), 30000), { kind: "updated", version: "1.1.0" });
});

test("an install that never starts or comes back on the old version fails", () => {
  const installing = { kind: "installing", version: "1.1.0", since: 0 };
  assert.deepEqual(next(installing, state(), 1000), installing, "still starting");
  assert.deepEqual(next(installing, state(), 9000), { kind: "failed", version: "1.1.0" });
  assert.deepEqual(next({ kind: "restarting", version: "1.1.0" }, state(), 30000), { kind: "failed", version: "1.1.0" });
});

test("check and install read the device's empty reply", async () => {
  const { api } = await import("../src/api.ts");
  const seen = [];
  const real = globalThis.fetch;
  globalThis.fetch = async (url, init) => {
    seen.push(`${init?.method ?? "GET"} ${url}`);
    return new Response(null, { status: 204 });
  };
  try {
    assert.equal(await api.firmwareCheck(), undefined);
    assert.equal(await api.firmwareInstall(), undefined);
  } finally {
    globalThis.fetch = real;
  }
  assert.deepEqual(seen, ["POST /api/v1/firmware/check", "POST /api/v1/firmware/install"]);
});
