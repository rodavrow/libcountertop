import { useState } from "react";
import { ActionIcon, Button, ColorInput, Group, Paper, Stack, Text, TextInput, Tooltip } from "@mantine/core";
import { IconArrowDown, IconArrowUp, IconPlus, IconTrash } from "@tabler/icons-react";
import type { AppGroup, NamedColor } from "./api";

// moved swaps a group with its neighbour, by = -1 up or +1 down.
export function moved(list: AppGroup[], at: number, by: number): AppGroup[] {
  const to = at + by;
  if (to < 0 || to >= list.length) return list;
  const out = list.slice();
  [out[at], out[to]] = [out[to], out[at]];
  return out;
}

// edited is whether the list differs from the saved one.
export function edited(saved: AppGroup[], now: AppGroup[]): boolean {
  if (saved.length !== now.length) return true;
  return saved.some(
    (g, i) =>
      g.id !== now[i].id || (g.name ?? "") !== (now[i].name ?? "") || (g.color ?? "") !== (now[i].color ?? ""),
  );
}

const colorLabels: Record<string, string> = {
  accent: "Accent",
  accent2: "Accent 2",
  success: "Success",
  warning: "Warning",
  danger: "Danger",
  muted: "Muted",
};

export function shownColor(palette: NamedColor[], color = ""): string {
  return palette.find((p) => p.name === color)?.color ?? color;
}

export function savedColor(palette: NamedColor[], picked: string): string {
  return palette.find((p) => p.color.toLowerCase() === picked.toLowerCase())?.name ?? picked;
}

type Props = {
  list: AppGroup[];
  setList: (change: (list: AppGroup[]) => AppGroup[]) => void;
  palette: NamedColor[];
  changed: boolean;
  busy: boolean;
  onSave: () => void;
  onReset: () => void;
};

// GroupsEditor edits the Apps screen's sections: rename, reorder, remove, add, reset.
export function GroupsEditor({ list, setList, palette, changed, busy, onSave, onReset }: Props) {
  const [fresh, setFresh] = useState("");
  const rename = (at: number, name: string) => setList((l) => l.map((g, i) => (i === at ? { ...g, name } : g)));
  const recolor = (at: number, color: string) => setList((l) => l.map((g, i) => (i === at ? { ...g, color } : g)));
  const add = () => {
    const name = fresh.trim();
    if (!name) return;
    setList((l) => [...l, { id: "", name, label: name }]);
    setFresh("");
  };

  return (
    <Paper withBorder p="md">
      <Stack gap="sm">
        <div>
          <Text fw={600}>Groups</Text>
          <Text size="sm" c="dimmed">
            The sections of the Apps screen, in order. Apps in a removed group go back to their usual one.
          </Text>
        </div>
        {list.map((g, i) => (
          <Group key={g.id || `new-${i}`} gap="xs" wrap="nowrap">
            <ActionIcon variant="subtle" onClick={() => setList((l) => moved(l, i, -1))} disabled={i === 0} aria-label="Move up">
              <IconArrowUp size={16} />
            </ActionIcon>
            <ActionIcon
              variant="subtle"
              onClick={() => setList((l) => moved(l, i, 1))}
              disabled={i === list.length - 1}
              aria-label="Move down"
            >
              <IconArrowDown size={16} />
            </ActionIcon>
            <TextInput
              style={{ flex: 1 }}
              value={g.name ?? ""}
              placeholder={g.label}
              maxLength={40}
              onChange={(e) => rename(i, e.currentTarget.value)}
              aria-label={`Name of ${g.label}`}
            />
            <ColorInput
              w={190}
              format="hex"
              value={shownColor(palette, g.color)}
              placeholder="Theme"
              withEyeDropper={false}
              swatches={palette.map((p) => p.color)}
              swatchesPerRow={6}
              closeOnColorSwatchClick
              rightSection={
                colorLabels[g.color ?? ""] && (
                  <Text size="xs" c="dimmed">
                    {colorLabels[g.color ?? ""]}
                  </Text>
                )
              }
              rightSectionWidth={64}
              onChange={(c) => recolor(i, savedColor(palette, c))}
              aria-label={`Color of ${g.label}`}
            />
            <Tooltip label="Remove group">
              <ActionIcon
                variant="subtle"
                color="red"
                onClick={() => setList((l) => l.filter((_, j) => j !== i))}
                disabled={list.length <= 1}
                aria-label="Remove group"
              >
                <IconTrash size={16} />
              </ActionIcon>
            </Tooltip>
          </Group>
        ))}
        <Group gap="xs" wrap="nowrap">
          <TextInput
            style={{ flex: 1 }}
            value={fresh}
            placeholder="New group"
            maxLength={40}
            onChange={(e) => setFresh(e.currentTarget.value)}
            onKeyDown={(e) => e.key === "Enter" && add()}
            aria-label="New group"
          />
          <Button variant="default" leftSection={<IconPlus size={16} />} onClick={add} disabled={!fresh.trim()}>
            Add
          </Button>
        </Group>
        <Group justify="space-between">
          <Button variant="subtle" onClick={onReset} disabled={busy}>
            Reset to defaults
          </Button>
          <Button onClick={onSave} disabled={busy || !changed}>
            Save groups
          </Button>
        </Group>
      </Stack>
    </Paper>
  );
}
