import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { AppIcon, IconFontFace } from "../src/AppIcon.tsx";

const render = (node) => renderToStaticMarkup(<MantineProvider forceColorScheme="dark">{node}</MantineProvider>);

test("an app's glyph is drawn in the device's icon font", () => {
  const html = render(<AppIcon app={{ id: "player", label: "Media", glyph: "\u{F040A}", own: "listen" }} colour="grape" />);
  assert.ok(html.includes("CountertopIcons"));
  assert.ok(html.includes("\u{F040A}"));
  assert.ok(html.includes('aria-label="Media"'));
});

test("an app with its own logo shows the logo", () => {
  const html = render(<AppIcon app={{ id: "jellyfin", label: "Jellyfin", svg: '<svg id="logo"></svg>', own: "watch" }} colour="red" />);
  assert.ok(html.includes('<svg id="logo">'));
});

test("an app with no icon falls back to its initials", () => {
  const html = render(<AppIcon app={{ id: "x", label: "Home alarm", own: "home" }} colour="blue" />);
  assert.ok(html.includes(">HA<"));
});

test("the icon font comes from the device", () => {
  assert.ok(render(<IconFontFace />).includes("/api/v1/appgroups/font"));
});
