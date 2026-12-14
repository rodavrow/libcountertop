import { useState } from "react";
import { ActionIcon, Group, Tooltip } from "@mantine/core";
import { IconDeviceSpeaker, IconHeadphones } from "@tabler/icons-react";
import { notifications } from "./notify";

type Props = {
  // src is the sound as a WAV the browser can play.
  src: string;
  // device plays the same sound on the device.
  device: () => Promise<void>;
  disabled?: boolean;
};

// SoundButtons plays a sound here, in the browser, or on the device.
export function SoundButtons({ src, device, disabled }: Props) {
  const [sending, setSending] = useState(false);

  const here = () => {
    new Audio(src).play().catch(() => notifications.error("This sound could not be played here."));
  };

  const there = () => {
    setSending(true);
    device()
      .catch((e: Error) => notifications.error(e.message))
      .finally(() => setSending(false));
  };

  return (
    <Group gap={4} wrap="nowrap">
      <Tooltip label="Play here">
        <ActionIcon variant="subtle" size={30} onClick={here} disabled={disabled} aria-label="Play here">
          <IconHeadphones size={16} />
        </ActionIcon>
      </Tooltip>
      <Tooltip label="Play on device">
        <ActionIcon
          variant="subtle"
          size={30}
          onClick={there}
          loading={sending}
          disabled={disabled}
          aria-label="Play on device"
        >
          <IconDeviceSpeaker size={16} />
        </ActionIcon>
      </Tooltip>
    </Group>
  );
}
