import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { AppsPreview, colourOf, initials, placed } from "../src/AppsPreview.tsx";

const g = (id, name = "", label = id) => ({ id, name, label });
const app = (id, label, own) => ({ id, label, own });
const apps = [app("lights", "Lights", "home"), app("player", "Media", "listen"), app("dashboard1", "Energy", "home")];

test("apps sit where they were moved, else their own group, else More, else the last", () => {
  const groups = [g("home"), g("listen"), g("group1", "Kitchen")];
  const out = placed(groups, apps, { dashboard1: "group1" });
  assert.deepEqual(out.map((s) => [s.group.id, s.apps.map((a) => a.id)]), [
    ["home", ["lights"]],
    ["listen", ["player"]],
    ["group1", ["dashboard1"]],
  ]);

  const noHome = [g("listen"), g("more")];
  const fallen = placed(noHome, apps, {});
  assert.deepEqual(fallen.map((s) => [s.group.id, s.apps.map((a) => a.id)]), [
    ["listen", ["player"]],
    ["more", ["lights", "dashboard1"]],
  ], "home removed: its apps go to More");

  const last = placed([g("watch"), g("group1", "Kitchen")], apps, {});
  assert.deepEqual(last.map((s) => s.group.id), ["group1"], "no own group, no More: the last group");
});

test("the preview shows the edited names, in the edited order, and hides empty groups", () => {
  const html = renderToStaticMarkup(
    <MantineProvider forceColorScheme="dark">
      <AppsPreview groups={[g("listen", "Music"), g("home", "", "Home"), g("watch")]} apps={apps} now={{}} />
    </MantineProvider>,
  );
  assert.ok(html.indexOf("Music") < html.indexOf("Home"), "listen, renamed Music, comes first");
  assert.ok(!html.includes(">watch<"), "an empty group is hidden");
  for (const a of apps) assert.ok(html.includes(a.label));
});

test("icons stand in as initials, in the group's colour", () => {
  assert.equal(initials("Home alarm"), "HA");
  assert.equal(initials("Radio"), "Ra");
  assert.equal(initials(""), "?");
  assert.equal(colourOf("home", 0), "blue");
  assert.equal(colourOf("group1", 6), colourOf("group2", 1), "custom groups cycle the colours");
});
