import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { edited, GroupsEditor, moved, savedColor, shownColor } from "../src/AppGroups.tsx";

const g = (id, name = "") => ({ id, name, label: name || id });
const palette = [
  { name: "accent", color: "#36b6d6" },
  { name: "warning", color: "#e0b25c" },
];

test("a swatch saves its theme color's name, anything else its hex", () => {
  assert.equal(savedColor(palette, "#36B6D6"), "accent");
  assert.equal(savedColor(palette, "#336699"), "#336699");
  assert.equal(savedColor(palette, ""), "");
  assert.equal(shownColor(palette, "warning"), "#e0b25c");
  assert.equal(shownColor(palette, "#336699"), "#336699");
  assert.equal(shownColor(palette, undefined), "");
});

test("groups move up and down, but not past the ends", () => {
  const list = [g("home"), g("watch"), g("talk")];
  assert.deepEqual(moved(list, 1, -1).map((x) => x.id), ["watch", "home", "talk"]);
  assert.deepEqual(moved(list, 1, 1).map((x) => x.id), ["home", "talk", "watch"]);
  assert.equal(moved(list, 0, -1), list, "the first stays first");
  assert.equal(moved(list, 2, 1), list, "the last stays last");
});

test("save lights up only when something changed", () => {
  const saved = [g("home"), g("watch")];
  assert.equal(edited(saved, saved.slice()), false);
  assert.equal(edited(saved, [g("watch"), g("home")]), true, "reordered");
  assert.equal(edited(saved, [g("home", "House"), g("watch")]), true, "renamed");
  assert.equal(edited(saved, [g("home")]), true, "removed");
  assert.equal(edited(saved, [...saved, g("", "Kids")]), true, "added");
  assert.equal(edited(saved, [{ ...g("home"), color: "#336699" }, g("watch")]), true, "recolored");
  assert.equal(edited(saved, [{ ...g("home"), color: "" }, g("watch")]), false, "an empty color follows the theme");
});

test("each group has a color field showing its theme color by name", () => {
  const html = renderToStaticMarkup(
    <MantineProvider forceColorScheme="light">
      <GroupsEditor
        list={[{ ...g("home"), color: "accent" }, { ...g("watch"), color: "#336699" }, g("more")]}
        setList={() => {}}
        palette={palette}
        changed={false}
        busy={false}
        onSave={() => {}}
        onReset={() => {}}
      />
    </MantineProvider>,
  );
  assert.ok(html.includes('aria-label="Color of home"'));
  assert.ok(html.includes('value="#36b6d6"'));
  assert.ok(html.includes(">Accent<"));
  assert.ok(html.includes('value="#336699"'));
  assert.ok(html.includes('placeholder="Theme"'));
});

test("the editor offers adding and resetting", () => {
  const html = renderToStaticMarkup(
    <MantineProvider forceColorScheme="light">
      <GroupsEditor
        list={[g("home")]}
        setList={() => {}}
        palette={palette}
        changed={false}
        busy={false}
        onSave={() => {}}
        onReset={() => {}}
      />
    </MantineProvider>,
  );
  assert.ok(html.includes("Reset to defaults"));
  assert.ok(html.includes('aria-label="New group"'));
});
