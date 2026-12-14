import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MantineProvider } from "@mantine/core";
import { IconSettings } from "@tabler/icons-react";
import { api } from "../src/api.ts";
import { Settings } from "../src/Settings.tsx";
import { SoundButtons } from "../src/SoundButtons.tsx";

const render = (node) => renderToStaticMarkup(<MantineProvider forceColorScheme="light">{node}</MantineProvider>);

test("a sound can be played here or on the device", () => {
  const html = render(<SoundButtons src="/x.wav" device={async () => {}} />);
  assert.ok(html.includes('aria-label="Play here"'));
  assert.ok(html.includes('aria-label="Play on device"'));
});

test("sound addresses carry names and tones safely", () => {
  assert.equal(api.soundURL("feedback", "chime", "chirp"), "/api/v1/sounds/feedback/chime?v=chirp");
  assert.equal(api.toneURL("custom:bed time"), "/api/v1/tones/custom%3Abed%20time");
});

test("the play buttons sit beside the fields they are asked for", () => {
  const field = (name, sound) => ({ id: `x_${name}`, name, title: name, group: "Feedback", kind: "choice", value: "chirp", choices: [], sound });
  const section = {
    key: "settings.volume", slug: "volume", title: "Sound", icon: IconSettings, count: 2,
    groups: [{ title: "Feedback", entries: [{ domain: "alerts", field: field("timer", true) }, { domain: "alerts", field: field("ring_for") }] }],
  };
  const html = render(
    <Settings section={section} focus="" change={async () => {}}
      extras={(domain, f) => (f.sound ? <SoundButtons src={api.soundURL(domain, f.name, f.value)} device={async () => {}} /> : null)} />,
  );
  assert.equal((html.match(/aria-label="Play here"/g) ?? []).length, 1, "only the sound row gets buttons");
});
