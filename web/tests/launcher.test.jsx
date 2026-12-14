import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { IconSettings } from "@tabler/icons-react";
import { Launcher, placements, shown } from "../src/Launcher.tsx";

const field = (name, value, kind = "choice") => ({ id: `x_${name}`, name, title: name, group: "", kind, value, choices: [] });
const section = {
  key: "appsections.title", slug: "appsections", title: "Dock and App Launcher", icon: IconSettings, count: 4,
  tierKey: "settings.tier.interface", tier: "Interface",
  groups: [
    { title: "Apps", entries: [
      { domain: "apps", field: field("order", "a,b", "text") },
      { domain: "apps", field: field("dock", "a", "text") },
      { domain: "apps", field: field("icons", "medium") },
    ] },
    { title: "Groups", entries: [{ domain: "appsections", field: field("player", "listen") }] },
  ],
};

test("app order and the raw dock are not shown; the rest is", () => {
  assert.equal(shown("apps", field("order", "")), false);
  assert.equal(shown("apps", field("dock", "")), false);
  assert.equal(shown("apps", field("icons", "")), true);
  assert.equal(shown("appsections", field("order", "")), true, "only the apps domain's order is hidden");
});

test("each app's group comes from its row", () => {
  assert.deepEqual(placements(section), { player: "listen" });
});

test("the page has an App Launcher tab and a Dock tab, without the app order", () => {
  const html = renderToStaticMarkup(
    <MantineProvider forceColorScheme="light">
      <Launcher section={section} focus="" change={async () => {}} dock={["player"]} onSaved={() => {}} />
    </MantineProvider>,
  );
  assert.ok(html.includes("App Launcher") && html.includes(">Dock<"));
  assert.ok(html.includes('id="f-x_icons"'), "the icon size row shows");
  assert.ok(!html.includes('id="f-x_order"'), "the app order is gone");
  assert.ok(html.includes("Preview of the dock"));
});
