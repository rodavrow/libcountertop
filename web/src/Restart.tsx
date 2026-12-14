import { useEffect, useState } from "react";
import { Alert, Button, Group, Loader, Paper, Stack, Text } from "@mantine/core";
import { IconPower } from "@tabler/icons-react";
import { api } from "./api";

// The device's own restart button, the one Home Assistant shows too.
export const restartButton = "restart";

const pollEvery = 2000;
const goneWithin = 60_000;
const backWithin = 300_000;

export type Phase =
  | { kind: "idle" }
  | { kind: "asked"; since: number }
  | { kind: "down"; since: number }
  | { kind: "back" }
  | { kind: "stuck"; why: string };

// after works out where a poll of the device leaves a restart.
export function after(phase: Phase, answered: boolean, now: number): Phase {
  switch (phase.kind) {
    case "asked":
      if (!answered) return { kind: "down", since: now };
      return now - phase.since > goneWithin ? { kind: "stuck", why: "The restart did not happen." } : phase;
    case "down":
      if (answered) return { kind: "back" };
      return now - phase.since > backWithin ? { kind: "stuck", why: "Not back yet; it may still be starting." } : phase;
    default:
      return phase;
  }
}

export function Restart() {
  const [phase, setPhase] = useState<Phase>({ kind: "idle" });
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState("");

  const waiting = phase.kind === "asked" || phase.kind === "down";
  useEffect(() => {
    if (!waiting) return;
    let stopped = false;
    let timer: number | undefined;
    const poll = () => {
      api
        .device()
        .then(
          () => true,
          () => false,
        )
        .then((answered) => {
          if (stopped) return;
          setPhase((p) => after(p, answered, Date.now()));
          timer = window.setTimeout(poll, pollEvery);
        });
    };
    timer = window.setTimeout(poll, pollEvery);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
    };
  }, [waiting]);

  useEffect(() => {
    if (phase.kind !== "back") return;
    const t = window.setTimeout(() => window.location.reload(), 1000);
    return () => window.clearTimeout(t);
  }, [phase.kind]);

  const restart = async () => {
    setConfirm(false);
    setError("");
    try {
      await api.press(restartButton);
      setPhase({ kind: "asked", since: Date.now() });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Try again");
    }
  };

  return (
    <Paper withBorder p="md">
      <Stack gap="sm">
        <div>
          <Text fw={600}>Restart</Text>
          <Text size="sm" c="dimmed">
            Restarts the whole device. This page reconnects when it is back.
          </Text>
        </div>
        {waiting ? (
          <Group gap="xs">
            <Loader size="xs" />
            <Text size="sm">{phase.kind === "asked" ? "Restarting…" : "Waiting for the device to come back…"}</Text>
          </Group>
        ) : phase.kind === "back" ? (
          <Alert color="green" variant="light">
            The device is back. Reloading the page…
          </Alert>
        ) : (
          <Group gap="xs">
            {confirm ? (
              <>
                <Button color="red" leftSection={<IconPower size={16} />} onClick={restart}>
                  Restart now
                </Button>
                <Button variant="subtle" onClick={() => setConfirm(false)}>
                  Cancel
                </Button>
              </>
            ) : (
              <Button variant="default" leftSection={<IconPower size={16} />} onClick={() => setConfirm(true)}>
                Restart device
              </Button>
            )}
          </Group>
        )}
        {phase.kind === "stuck" && (
          <Alert color="red" variant="light">
            {phase.why}
          </Alert>
        )}
        {error && (
          <Alert color="red" variant="light">
            {error}
          </Alert>
        )}
      </Stack>
    </Paper>
  );
}
