import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { left, quick, reads, share, Timers } from "../src/Timers.tsx";

test("the big buttons match the device's", () => {
  assert.deepEqual(quick, [5, 10, 30, 60]);
});

test("time left reads as the device shows it", () => {
  assert.equal(reads(90_000), "1:30");
  assert.equal(reads(59_100), "1:00", "a part second rounds up, as a countdown does");
  assert.equal(reads(3_725_000), "1:02:05");
  assert.equal(reads(0), "0:00");
});

test("a running timer counts down between polls; paused and finished ones hold", () => {
  const e = { id: "a", left_ms: 10_000, of_ms: 60_000 };
  assert.equal(left(e, 1000, 4000), 7000);
  assert.equal(left(e, 1000, 99_000), 0, "never below zero");
  assert.equal(left({ ...e, paused: true }, 1000, 4000), 10_000);
  assert.equal(left({ ...e, done: true, left_ms: 0 }, 1000, 4000), 0);
});

test("the ring shows how much is left", () => {
  const e = { id: "a", left_ms: 0, of_ms: 60_000 };
  assert.equal(share(e, 30_000), 50);
  assert.equal(share({ ...e, done: true }, 0), 100, "a finished timer fills its ring");
  assert.equal(share({ ...e, of_ms: 0 }, 5000), 0);
});

test("the page offers every big button and a custom timer", () => {
  const html = renderToStaticMarkup(<MantineProvider forceColorScheme="light"><Timers onSignedOut={() => {}} /></MantineProvider>);
  for (const m of quick) assert.ok(html.includes(`aria-label="Start a ${m} minute timer"`));
  assert.ok(html.includes('aria-label="Custom timer"'));
});
