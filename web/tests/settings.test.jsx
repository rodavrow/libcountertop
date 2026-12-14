import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { IconSettings } from "@tabler/icons-react";
import { SettingsLink } from "../src/SettingsLink.tsx";
import { Settings, tabFor } from "../src/Settings.tsx";
import { sections } from "../src/sections.ts";

const field = (id, kind = "toggle") => ({ id, name: id, title: id, group: "General", kind, value: kind === "toggle" ? "on" : "25" });
const section = (groups = 1) => ({
  key: "settings.system", slug: "system", title: "System", icon: IconSettings, count: groups,
  groups: Array.from({ length: groups }, (_, i) => ({ title: `Group ${i}`, entries: [{ domain: "diag", field: field(`setting-${i}`) }] })),
});

test("settings links open their section, however many groups it has", () => {
  for (const groups of [1, 3]) {
    const visits = [];
    const link = SettingsLink({ section: section(groups), active: false, go: (...args) => visits.push(args) });
    link.props.onClick();
    assert.deepEqual(visits, [["system"]]);
    assert.equal(link.props.children, undefined, "no group links under the section");
  }
});

test("home, alerts, cameras and system retain and render their fields", () => {
  const domains = [
    { domain: "home", section_key: "home.title", section: "Home control", fields: [field("home_enabled")] },
    { domain: "alerts", section_key: "alerts.page", section: "System alerts", fields: [field("alerts_ring_for", "number")] },
    { domain: "camera", section_key: "settings.camera", section: "Camera", fields: [field("camera_brightness", "number")] },
    { domain: "diag", section_key: "settings.system", section: "System", fields: [field("diag_low_memory")] },
  ];
  const grouped = sections(domains);
  assert.equal(grouped.length, 4);
  for (const s of grouped) {
    assert.equal(s.count, 1);
    const html = renderToStaticMarkup(<MantineProvider forceColorScheme="light"><Settings section={s} focus="" change={async () => {}} /></MantineProvider>);
    assert.ok(html.includes(`id="f-${s.groups[0].entries[0].field.id}"`));
    assert.ok(html.includes(s.groups[0].entries[0].field.title));
  }
});

test("a section with several groups shows them as tabs and keeps every field", () => {
  const s = section(3);
  const html = renderToStaticMarkup(<MantineProvider forceColorScheme="light"><Settings section={s} focus="" change={async () => {}} /></MantineProvider>);
  assert.equal((html.match(/role="tab"/g) ?? []).length, 3);
  for (let i = 0; i < 3; i++) {
    assert.ok(html.includes(`id="f-setting-${i}"`), `field ${i} is on the page`);
    assert.ok(html.includes(`id="g-system-${i}"`), `group ${i} keeps its anchor`);
  }
});

test("a single group stays a plain list", () => {
  const html = renderToStaticMarkup(<MantineProvider forceColorScheme="light"><Settings section={section()} focus="" change={async () => {}} /></MantineProvider>);
  assert.ok(!html.includes('role="tab"'));
});

test("sidebar groups and search results open the tab that holds them", () => {
  const s = section(3);
  assert.equal(tabFor(s, ""), "");
  assert.equal(tabFor(s, "g-system-2"), "g-system-2");
  assert.equal(tabFor(s, "setting-1"), "g-system-1");
  assert.equal(tabFor(s, "somewhere-else"), "");
});

test("a section's note shows under its title", () => {
  const domains = [{ domain: "customdashboards", section_key: "customdashboards.title", section: "Custom dashboards",
    section_note: "A restart is required to apply changes.", fields: [field("slot")] }];
  const [s] = sections(domains);
  assert.equal(s.note, "A restart is required to apply changes.");
  const html = renderToStaticMarkup(<MantineProvider forceColorScheme="light"><Settings section={s} focus="" change={async () => {}} /></MantineProvider>);
  assert.ok(html.includes("A restart is required to apply changes."));

  const [plain] = sections([{ ...domains[0], section_note: undefined }]);
  assert.equal(plain.note, undefined);
  assert.ok(!renderToStaticMarkup(<MantineProvider forceColorScheme="light"><Settings section={plain} focus="" change={async () => {}} /></MantineProvider>).includes('role="alert"'));
});

test("a note about restarting shows only while a restart is pending", () => {
  const domains = [{ domain: "customdashboards", section_key: "customdashboards.title", section: "Custom dashboards",
    section_note: "A restart is required to apply changes.", section_note_on_restart: true, fields: [field("slot")] }];
  const [s] = sections(domains);
  const render = (restartNeeded) => renderToStaticMarkup(
    <MantineProvider forceColorScheme="light"><Settings section={s} focus="" change={async () => {}} restartNeeded={restartNeeded} /></MantineProvider>);
  assert.ok(!render(false).includes("A restart is required"), "no restart pending, no note");
  assert.ok(render(true).includes("A restart is required"), "a restart pending shows the note");
});

test("sections gather under their top-level headings, in order", async () => {
  const { tiers } = await import("../src/sections.ts");
  const d = (domain, key, label, tierKey, tier) => ({
    domain, section_key: key, section: label, tier_key: tierKey, tier, fields: [field(domain)],
  });
  const grouped = tiers(sections([
    d("network", "settings.network", "Network", "settings.tier.general", "General settings"),
    d("media", "settings.connectivity", "Connectivity", "settings.tier.general", "General settings"),
    d("screen", "settings.display", "Display", "settings.tier.interface", "Interface"),
    d("voice", "voice.title", "Voice triggers", "settings.tier.voice", "Voice"),
    d("youtube", "settings.features", "Connected services", "settings.tier.applications", "Applications"),
  ]));
  assert.deepEqual(grouped.map((t) => t.label), ["General settings", "Interface", "Voice", "Applications"]);
  assert.deepEqual(grouped[0].sections.map((s) => s.title), ["Network", "Connectivity"]);
});

test("a section with no heading sits under the general settings", () => {
  const [s] = sections([{ domain: "x", section_key: "x.title", section: "X", fields: [field("x")] }]);
  assert.equal(s.tierKey, "settings.tier.general");
});
