import { useCallback, useEffect, useState } from "react";
import { Badge, Button, Group, Loader, Paper, Slider, Stack, Switch, Text, ThemeIcon, Title } from "@mantine/core";
import { IconBluetooth, IconPlugConnected, IconPlugConnectedX, IconRadar, IconTrash } from "@tabler/icons-react";
import { api, SignedOut, type Nearby, type Speaker } from "./api";
import { notifications } from "./notify";

const levels = [-18, -15, -12, -9, -6, -3, 0];
const offsetMost = 200;
const settling = 2000;

const connecting = new Set(["dialing", "pairing", "looking", "searching", "signalling", "discovering", "asking", "configuring", "opening"]);

function status(s: Speaker): { label: string; color: string } {
  if (s.playing) return { label: "Playing", color: "teal" };
  if (connecting.has(s.stage)) return { label: "Connecting", color: "yellow" };
  if (s.linked) return { label: "Connected", color: "blue" };
  return { label: "Not connected", color: "gray" };
}

export function Speakers({ onSignedOut }: { onSignedOut: (e: unknown) => void }) {
  const [list, setList] = useState<Speaker[]>();
  const [nearby, setNearby] = useState<Nearby[]>();
  const [scanning, setScanning] = useState(false);

  const fail = useCallback(
    (e: Error) => (e instanceof SignedOut ? onSignedOut(e) : notifications.error(e.message)),
    [onSignedOut],
  );

  const load = useCallback(() => {
    api.speakers().then(setList).catch(fail);
  }, [fail]);

  useEffect(() => {
    load();
    window.addEventListener("focus", load);
    return () => window.removeEventListener("focus", load);
  }, [load]);

  const pending = list?.some((s) => connecting.has(s.stage)) ?? false;
  useEffect(() => {
    if (!pending) return;
    const again = window.setTimeout(load, settling);
    return () => window.clearTimeout(again);
  }, [pending, list, load]);

  const run = (p: Promise<unknown>) => p.then(load).catch(fail);

  const scan = () => {
    setScanning(true);
    api
      .scanSpeakers()
      .then(setNearby)
      .catch(fail)
      .finally(() => setScanning(false));
  };

  const known = new Set((list ?? []).map((s) => s.address.toUpperCase()));
  const found = (nearby ?? []).filter((n) => n.audio && !known.has(n.address.toUpperCase()));

  return (
    <Stack gap="lg" maw={760}>
      <Group gap="sm">
        <ThemeIcon variant="light" size="lg" radius="md">
          <IconBluetooth size={20} stroke={1.6} />
        </ThemeIcon>
        <Title order={3}>Bluetooth speakers</Title>
      </Group>

      {list && list.length === 0 && (
        <Paper withBorder p="xl">
          <Text c="dimmed" ta="center">
            No speakers or headphones yet
          </Text>
        </Paper>
      )}

      <Stack gap="sm">
        {(list ?? []).map((s) => {
          const st = status(s);
          return (
            <Paper key={s.address} withBorder p="md">
              <Stack gap="sm">
                <Group justify="space-between" wrap="nowrap">
                  <Stack gap={0} style={{ minWidth: 0 }}>
                    <Group gap="xs" wrap="nowrap">
                      <Text fw={600} truncate>
                        {s.name || s.address}
                      </Text>
                      <Badge variant="light" color={st.color} size="sm">
                        {st.label}
                      </Badge>
                    </Group>
                    <Text size="xs" c="dimmed" ff="monospace">
                      {s.address}
                    </Text>
                  </Stack>
                  <Group gap="xs" wrap="nowrap">
                    {s.linked ? (
                      <Button
                        size="xs"
                        variant="default"
                        leftSection={<IconPlugConnectedX size={16} />}
                        onClick={() => run(api.speaker("disconnect", s.address))}
                      >
                        Disconnect
                      </Button>
                    ) : (
                      <Button
                        size="xs"
                        leftSection={<IconPlugConnected size={16} />}
                        disabled={connecting.has(s.stage)}
                        onClick={() => run(api.speaker("connect", s.address))}
                      >
                        Connect
                      </Button>
                    )}
                    <Button
                      size="xs"
                      variant="subtle"
                      color="red"
                      leftSection={<IconTrash size={16} />}
                      onClick={() => run(api.speaker("forget", s.address))}
                    >
                      Forget
                    </Button>
                  </Group>
                </Group>
                <Group gap="xl">
                  <Switch
                    label="Connect automatically"
                    checked={s.autoconnect}
                    onChange={(e) => run(api.setSpeaker(s.address, "autoconnect", e.currentTarget.checked ? "on" : "off"))}
                  />
                  <Switch
                    label="In this room"
                    checked={s.in_room}
                    onChange={(e) => run(api.setSpeaker(s.address, "in_room", e.currentTarget.checked ? "on" : "off"))}
                  />
                </Group>
                <Stack gap={4}>
                  <Text size="sm">Level: {s.level} dB</Text>
                  <Slider
                    min={levels[0]}
                    max={0}
                    step={3}
                    defaultValue={s.level}
                    marks={levels.map((v) => ({ value: v }))}
                    label={(v) => `${v} dB`}
                    onChangeEnd={(v) => run(api.setSpeaker(s.address, "level", String(v)))}
                  />
                </Stack>
                <Stack gap={4}>
                  <Text size="sm">
                    Delay adjustment: {s.offset > 0 ? "+" : ""}
                    {s.offset} ms{s.linked ? ` (speaker reports ${s.delay} ms)` : ""}
                  </Text>
                  <Slider
                    min={-offsetMost}
                    max={offsetMost}
                    step={10}
                    defaultValue={s.offset}
                    label={(v) => `${v} ms`}
                    onChangeEnd={(v) => run(api.setSpeaker(s.address, "offset", String(v)))}
                  />
                </Stack>
              </Stack>
            </Paper>
          );
        })}
      </Stack>

      <Group justify="space-between">
        <Title order={5}>Nearby</Title>
        <Button
          variant="default"
          leftSection={scanning ? <Loader size={14} /> : <IconRadar size={16} />}
          onClick={scan}
          disabled={scanning}
        >
          {scanning ? "Looking…" : "Scan"}
        </Button>
      </Group>
      {nearby && !scanning && found.length === 0 && (
        <Text c="dimmed" size="sm">
          No headphones or speakers found
        </Text>
      )}
      <Stack gap="xs">
        {found.map((n) => (
          <Paper key={n.address} withBorder p="sm">
            <Group justify="space-between" wrap="nowrap">
              <Stack gap={0} style={{ minWidth: 0 }}>
                <Text truncate>{n.name || n.address}</Text>
                <Text size="xs" c="dimmed" ff="monospace">
                  {n.address} · {n.rssi} dBm
                </Text>
              </Stack>
              <Button size="xs" onClick={() => run(api.speaker("connect", n.address).then(() => setNearby(undefined)))}>
                Connect
              </Button>
            </Group>
          </Paper>
        ))}
      </Stack>
    </Stack>
  );
}
