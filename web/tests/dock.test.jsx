import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { DockEditor, docked, swapped } from "../src/DockEditor.tsx";

const app = (id, label, own) => ({ id, label, own });
const apps = [app("player", "Media", "listen"), app("calls", "Intercom", "more"), app("timers", "Timers", "everyday")];

test("the dock lists its apps in order and skips ones the device no longer has", () => {
  assert.deepEqual(docked(["timers", "gone", "player"], apps).map((a) => a.id), ["timers", "player"]);
});

test("docked apps move up and down, but not past the ends", () => {
  assert.deepEqual(swapped(["a", "b", "c"], 1, -1), ["b", "a", "c"]);
  assert.deepEqual(swapped(["a", "b", "c"], 1, 1), ["a", "c", "b"]);
  const dock = ["a", "b"];
  assert.equal(swapped(dock, 0, -1), dock);
  assert.equal(swapped(dock, 1, 1), dock);
});

test("the dock preview shows the fixed buttons and the docked apps", () => {
  const html = renderToStaticMarkup(
    <MantineProvider forceColorScheme="dark">
      <DockEditor dock={["timers", "player"]} apps={apps} groups={[]} now={{}} onDock={() => {}} />
    </MantineProvider>,
  );
  assert.ok(html.includes('aria-label="Preview of the dock"'));
  assert.ok(html.indexOf(">Ti<") < html.indexOf(">Me<"), "timers before media, as docked");
  assert.ok(html.includes("Take Timers out of the dock"));
  assert.ok(!html.includes("Take Intercom out of the dock"), "intercom is not docked");
});
