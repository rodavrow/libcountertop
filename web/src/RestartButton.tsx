import { useEffect, useState } from "react";
import { ActionIcon, Alert, Button, Group, Indicator, Loader, Modal, Stack, Text, Tooltip } from "@mantine/core";
import { IconRotateClockwise } from "@tabler/icons-react";
import { api } from "./api";
import { after, type Phase } from "./Restart";

const pollEvery = 1500;

// label is what the button says about itself.
export function label(needed: boolean): string {
  return needed ? "Restart to apply changes" : "Restart";
}

// RestartButton restarts the app, not the device, and lights up when settings wait on it.
export function RestartButton({ needed }: { needed: boolean }) {
  const [asking, setAsking] = useState(false);
  const [phase, setPhase] = useState<Phase>({ kind: "idle" });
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
    const t = window.setTimeout(() => window.location.reload(), 500);
    return () => window.clearTimeout(t);
  }, [phase.kind]);

  const restart = async () => {
    setError("");
    try {
      await api.restart();
      setPhase({ kind: "asked", since: Date.now() });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Try again");
    }
  };

  const busy = phase.kind !== "idle" && phase.kind !== "stuck";
  return (
    <>
      <Tooltip label={label(needed)}>
        <Indicator disabled={!needed} color="orange" size={9} offset={4} processing>
          <ActionIcon
            variant={needed ? "light" : "default"}
            color={needed ? "orange" : undefined}
            size={32}
            onClick={() => setAsking(true)}
            aria-label={label(needed)}
          >
            <IconRotateClockwise size={16} />
          </ActionIcon>
        </Indicator>
      </Tooltip>
      <Modal
        opened={asking}
        onClose={() => !busy && setAsking(false)}
        withCloseButton={!busy}
        closeOnClickOutside={!busy}
        title={needed ? "Restart to apply changes" : "Restart"}
        centered
      >
        <Stack gap="sm">
          {phase.kind === "idle" || phase.kind === "stuck" ? (
            <Text size="sm">
              {needed ? "Some changes are applied only after a restart. " : ""}
              The app restarts in a few seconds and this page reconnects. The device itself keeps running.
            </Text>
          ) : phase.kind === "back" ? (
            <Alert color="green" variant="light">
              Back up. Reloading the page…
            </Alert>
          ) : (
            <Group gap="xs">
              <Loader size="xs" />
              <Text size="sm">{phase.kind === "asked" ? "Restarting…" : "Waiting for it to come back…"}</Text>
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
          {!busy && (
            <Group justify="flex-end" gap="xs">
              <Button variant="subtle" onClick={() => setAsking(false)}>
                Cancel
              </Button>
              <Button color="orange" leftSection={<IconRotateClockwise size={16} />} onClick={restart}>
                Restart now
              </Button>
            </Group>
          )}
        </Stack>
      </Modal>
    </>
  );
}
