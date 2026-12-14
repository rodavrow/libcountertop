import { useCallback, useEffect, useRef, useState } from "react";
import { Alert, Anchor, Badge, Button, Group, Loader, Paper, Progress, Stack, Text } from "@mantine/core";
import { IconDownload, IconRefresh } from "@tabler/icons-react";
import { api, type FirmwareState } from "./api";

const pollEvery = 1000;
const settleCheck = 1500;
const settleInstall = 8000;

type Phase =
  | { kind: "idle" }
  | { kind: "checking"; since: number }
  | { kind: "installing"; version: string; since: number }
  | { kind: "restarting"; version: string }
  | { kind: "updated"; version: string }
  | { kind: "failed"; version: string };

// next works out where a poll leaves the card.
export function next(phase: Phase, s: FirmwareState | undefined, now: number): Phase {
  switch (phase.kind) {
    case "checking":
      if (!s) return phase;
      return s.finding === "checking" || now - phase.since < settleCheck ? phase : { kind: "idle" };
    case "installing":
    case "restarting":
      if (!s) return { kind: "restarting", version: phase.version };
      if (s.version === phase.version) return { kind: "updated", version: phase.version };
      if (s.installing) return { kind: "installing", version: phase.version, since: "since" in phase ? phase.since : now };
      if (phase.kind === "installing" && now - phase.since < settleInstall) return phase;
      return { kind: "failed", version: phase.version };
    default:
      return phase;
  }
}

const busy = (p: Phase) => p.kind === "checking" || p.kind === "installing" || p.kind === "restarting" || p.kind === "updated";

export function Updates() {
  const [state, setState] = useState<FirmwareState>();
  const [phase, setPhase] = useState<Phase>({ kind: "idle" });
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState("");
  const timer = useRef<number | undefined>(undefined);

  const load = useCallback(() => {
    api
      .firmware()
      .then((s) => {
        setState(s);
        if (s.installing) setPhase({ kind: "installing", version: s.installing.version, since: Date.now() });
        else if (s.finding === "checking") setPhase({ kind: "checking", since: Date.now() });
      })
      .catch((e: Error) => setError(e.message));
  }, []);
  useEffect(load, [load]);

  const polling = busy(phase) && phase.kind !== "updated";
  useEffect(() => {
    if (!polling) return;
    let stopped = false;
    const poll = () => {
      api
        .firmware(AbortSignal.timeout(3000))
        .then(
          (s) => {
            if (stopped) return;
            setState(s);
            setPhase((p) => next(p, s, Date.now()));
          },
          () => !stopped && setPhase((p) => next(p, undefined, Date.now())),
        )
        .finally(() => {
          if (!stopped) timer.current = window.setTimeout(poll, pollEvery);
        });
    };
    timer.current = window.setTimeout(poll, pollEvery);
    return () => {
      stopped = true;
      window.clearTimeout(timer.current);
    };
  }, [polling]);

  useEffect(() => {
    if (phase.kind !== "updated") return;
    const t = window.setTimeout(() => window.location.reload(), 2000);
    return () => window.clearTimeout(t);
  }, [phase.kind]);

  const check = async () => {
    setError("");
    setConfirm(false);
    try {
      await api.firmwareCheck();
      setPhase({ kind: "checking", since: Date.now() });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Try again");
    }
  };

  const install = async (version: string) => {
    setError("");
    setConfirm(false);
    try {
      await api.firmwareInstall();
      setPhase({ kind: "installing", version, since: Date.now() });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Try again");
    }
  };

  if (!state) {
    return (
      <Paper withBorder p="md">
        {error ? <Text c="red">{error}</Text> : <Loader size="sm" />}
      </Paper>
    );
  }

  const available = state.available;
  const at = Math.round((state.installing?.at ?? 0) * 100);

  return (
    <Paper withBorder p="md">
      <Stack gap="sm">
        <Group justify="space-between" wrap="nowrap">
          <div style={{ minWidth: 0 }}>
            <Text fw={600}>Software update</Text>
            <Text size="sm" c="dimmed" truncate>
              Running {state.version}
            </Text>
          </div>
          <Badge variant="light">{state.channel} channel</Badge>
        </Group>

        {phase.kind === "installing" ? (
          <Stack gap={4}>
            <Text size="sm">
              Installing {phase.version} · {at}%
            </Text>
            <Progress value={at} animated />
          </Stack>
        ) : phase.kind === "restarting" ? (
          <Group gap="xs">
            <Loader size="xs" />
            <Text size="sm">Restarting into {phase.version}…</Text>
          </Group>
        ) : phase.kind === "updated" ? (
          <Alert color="green" variant="light">
            Updated to {phase.version}. Reloading the page…
          </Alert>
        ) : phase.kind === "checking" || state.finding === "checking" ? (
          <Group gap="xs">
            <Loader size="xs" />
            <Text size="sm">Checking for updates…</Text>
          </Group>
        ) : (
          <Text size="sm" c={state.finding === "unreachable" ? "red" : undefined}>
            {state.finding === "available" && available ? (
              <>
                {available.version} available
                {available.release_url && (
                  <>
                    {" · "}
                    <Anchor href={available.release_url} target="_blank" rel="noreferrer">
                      Release notes
                    </Anchor>
                  </>
                )}
              </>
            ) : state.finding === "current" ? (
              "Up to date"
            ) : state.finding === "unreachable" ? (
              "Couldn't reach the update server"
            ) : (
              "Not checked yet"
            )}
          </Text>
        )}

        {phase.kind === "failed" && (
          <Alert color="red" variant="light">
            {phase.version} did not install. The device log has the reason.
          </Alert>
        )}
        {error && (
          <Alert color="red" variant="light">
            {error}
          </Alert>
        )}

        <Group gap="xs">
          <Button
            variant="default"
            leftSection={<IconRefresh size={16} />}
            onClick={check}
            disabled={busy(phase)}
          >
            Check for updates
          </Button>
          {available && !busy(phase) &&
            (confirm ? (
              <>
                <Button color="red" leftSection={<IconDownload size={16} />} onClick={() => install(available.version)}>
                  Install {available.version} and restart
                </Button>
                <Button variant="subtle" onClick={() => setConfirm(false)}>
                  Cancel
                </Button>
              </>
            ) : (
              <Button leftSection={<IconDownload size={16} />} onClick={() => setConfirm(true)}>
                Install {available.version}
              </Button>
            ))}
        </Group>
      </Stack>
    </Paper>
  );
}
