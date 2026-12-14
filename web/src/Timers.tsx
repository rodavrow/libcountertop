import { useCallback, useEffect, useState } from "react";
import {
  ActionIcon,
  Button,
  Card,
  Collapse,
  Group,
  NumberInput,
  RingProgress,
  SimpleGrid,
  Stack,
  Text,
  TextInput,
  Title,
  Tooltip,
  UnstyledButton,
} from "@mantine/core";
import { IconPlayerPause, IconPlayerPlay, IconPlayerStop, IconPlus, IconX } from "@tabler/icons-react";
import { api, SignedOut, type TimerEntry, type TimersView } from "./api";
import { notifications } from "./notify";

// quick are the big buttons, in minutes, as on the device.
export const quick = [5, 10, 30, 60];

const pollRunning = 1000;
const pollIdle = 5000;

// left is how long a timer has to go now, counted on from when the device said.
export function left(e: TimerEntry, saidAt: number, now: number): number {
  if (e.paused || e.done) return Math.max(e.left_ms, 0);
  return Math.max(e.left_ms - (now - saidAt), 0);
}

// reads is a time left as the device shows it: h:mm:ss, or m:ss under an hour.
export function reads(ms: number): string {
  const all = Math.ceil(ms / 1000);
  const h = Math.floor(all / 3600);
  const m = Math.floor((all % 3600) / 60);
  const s = all % 60;
  const two = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`;
}

// share is how much of a timer is left, for its ring.
export function share(e: TimerEntry, leftMs: number): number {
  if (e.done) return 100;
  if (e.of_ms <= 0) return 0;
  return Math.min(Math.max((leftMs / e.of_ms) * 100, 0), 100);
}

export function Timers({ onSignedOut }: { onSignedOut: (e: unknown) => void }) {
  const [view, setView] = useState<TimersView>();
  const [saidAt, setSaidAt] = useState(0);
  const [now, setNow] = useState(Date.now());
  const [custom, setCustom] = useState(false);

  const failed = useCallback(
    (e: unknown) =>
      e instanceof SignedOut ? onSignedOut(e) : notifications.error(e instanceof Error ? e.message : "Try again"),
    [onSignedOut],
  );
  const load = useCallback(() => {
    api.timers().then((v) => {
      setView(v);
      setSaidAt(Date.now());
    }, failed);
  }, [failed]);

  const ticking = view?.timers.some((e) => !e.paused && !e.done) || view?.ringing;
  useEffect(() => {
    load();
    const t = window.setInterval(load, ticking ? pollRunning : pollIdle);
    return () => window.clearInterval(t);
  }, [load, ticking]);
  useEffect(() => {
    if (!ticking) return;
    const t = window.setInterval(() => setNow(Date.now()), 250);
    return () => window.clearInterval(t);
  }, [ticking]);

  const run = (p: Promise<void>) => p.then(load, failed);

  return (
    <Stack gap="lg" maw={900}>
      <Title order={3}>Timers</Title>

      {view && view.timers.length > 0 && (
        <SimpleGrid cols={{ base: 1, xs: 2, md: 3 }} spacing="lg">
          {view.timers.map((e) => (
            <TimerCard key={e.id} e={e} leftMs={left(e, saidAt, now)} run={run} />
          ))}
        </SimpleGrid>
      )}

      <Stack gap="sm">
        <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6}>
          New timer
        </Text>
        <Group gap="md">
          {quick.map((m) => (
            <Round key={m} onClick={() => run(api.startTimer("", m * 60))} label={`Start a ${m} minute timer`}>
              <Text fz={30} fw={700} c="blue" lh={1}>
                {m}
              </Text>
              <Text size="sm" c="dimmed">
                min
              </Text>
            </Round>
          ))}
          <Round onClick={() => setCustom((c) => !c)} label="Custom timer">
            <IconPlus size={30} />
            <Text size="sm" c="dimmed">
              Custom
            </Text>
          </Round>
        </Group>
        <Collapse expanded={custom}>
          <Custom
            onStart={(name, seconds) =>
              run(api.startTimer(name, seconds)).then(() => setCustom(false))
            }
          />
        </Collapse>
      </Stack>
    </Stack>
  );
}

function Round({ children, onClick, label }: { children: React.ReactNode; onClick: () => void; label: string }) {
  return (
    <UnstyledButton
      onClick={onClick}
      aria-label={label}
      style={{
        width: 104,
        height: 104,
        borderRadius: "50%",
        background: "var(--mantine-color-default)",
        border: "1px solid var(--mantine-color-default-border)",
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        gap: 4,
      }}
    >
      {children}
    </UnstyledButton>
  );
}

function TimerCard({ e, leftMs, run }: { e: TimerEntry; leftMs: number; run: (p: Promise<void>) => void }) {
  const color = e.failed ? "red" : e.done ? "orange" : e.paused ? "gray" : "blue";
  const note = e.failed ? "Not sent" : e.done ? "Time's up" : e.paused ? "Paused" : undefined;
  return (
    <Card withBorder padding="lg">
      <Stack align="center" gap="sm">
        <RingProgress
          size={200}
          thickness={14}
          roundCaps
          sections={[{ value: share(e, leftMs), color }]}
          label={
            <Stack gap={2} align="center">
              <Text fz={36} fw={700} lh={1} ff="monospace">
                {e.done ? "0:00" : reads(leftMs)}
              </Text>
              {e.name && (
                <Text size="sm" truncate maw={140}>
                  {e.name}
                </Text>
              )}
              {note && (
                <Text size="xs" c={color}>
                  {note}
                </Text>
              )}
            </Stack>
          }
        />
        <Group gap="sm">
          {e.done ? (
            <Button color="orange" leftSection={<IconPlayerStop size={16} />} onClick={() => run(api.stopTimers())}>
              Stop
            </Button>
          ) : (
            <>
              <Tooltip label="Cancel">
                <ActionIcon variant="default" size={44} radius="xl" onClick={() => run(api.cancelTimer(e.id))} aria-label="Cancel">
                  <IconX size={20} />
                </ActionIcon>
              </Tooltip>
              <Tooltip label={e.paused ? "Resume" : "Pause"}>
                <ActionIcon
                  variant="light"
                  size={44}
                  radius="xl"
                  onClick={() => run(e.paused ? api.resumeTimer(e.id) : api.pauseTimer(e.id))}
                  aria-label={e.paused ? "Resume" : "Pause"}
                >
                  {e.paused ? <IconPlayerPlay size={20} /> : <IconPlayerPause size={20} />}
                </ActionIcon>
              </Tooltip>
            </>
          )}
        </Group>
      </Stack>
    </Card>
  );
}

function Custom({ onStart }: { onStart: (name: string, seconds: number) => void }) {
  const [h, setH] = useState(0);
  const [m, setM] = useState(5);
  const [s, setS] = useState(0);
  const [name, setName] = useState("");
  const seconds = h * 3600 + m * 60 + s;
  const part = (label: string, value: number, set: (v: number) => void, most: number) => (
    <NumberInput
      label={label}
      value={value}
      min={0}
      max={most}
      clampBehavior="strict"
      allowDecimal={false}
      onChange={(v) => set(typeof v === "number" ? v : 0)}
      w={90}
    />
  );
  return (
    <Card withBorder padding="md">
      <Group align="flex-end" gap="sm">
        {part("Hours", h, setH, 23)}
        {part("Minutes", m, setM, 59)}
        {part("Seconds", s, setS, 59)}
        <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} maxLength={60} w={180} />
        <Button disabled={seconds <= 0} onClick={() => onStart(name.trim(), seconds)}>
          Start
        </Button>
      </Group>
    </Card>
  );
}
