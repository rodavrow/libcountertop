import { useState } from "react";
import { ActionIcon, Group, Paper, Select, Stack, Text, Tooltip } from "@mantine/core";
import { IconArrowDown, IconArrowUp, IconLayoutGrid, IconMoon, IconSettings, IconTrash } from "@tabler/icons-react";
import type { AppGroup, GroupedApp } from "./api";
import { colourOf, placed } from "./AppsPreview";
import { AppIcon, IconFontFace } from "./AppIcon";

// docked is the dock's apps in its order, leaving out any the device no longer has.
export function docked(dock: string[], apps: GroupedApp[]): GroupedApp[] {
  return dock.map((id) => apps.find((a) => a.id === id)).filter((a): a is GroupedApp => !!a);
}

// swapped moves a docked app one place, by = -1 up or +1 down.
export function swapped(dock: string[], at: number, by: number): string[] {
  const to = at + by;
  if (to < 0 || to >= dock.length) return dock;
  const out = dock.slice();
  [out[at], out[to]] = [out[to], out[at]];
  return out;
}

function Fixed({ icon: Icon, label }: { icon: typeof IconSettings; label: string }) {
  return (
    <Tooltip label={label}>
      <div style={{ width: 34, height: 34, display: "flex", alignItems: "center", justifyContent: "center" }}>
        <Icon size={20} color="var(--mantine-color-gray-4)" />
      </div>
    </Tooltip>
  );
}

// DockEditor sets which apps the dock holds, and in what order, with a preview of the dock.
export function DockEditor({
  dock,
  apps,
  groups,
  now,
  onDock,
}: {
  dock: string[];
  apps: GroupedApp[];
  groups: AppGroup[];
  now: Record<string, string>;
  onDock: (ids: string[]) => void;
}) {
  const [adding, setAdding] = useState<string | null>(null);
  const shown = docked(dock, apps);
  const colour = new Map<string, string>();
  for (const s of placed(groups, apps, now)) {
    for (const a of s.apps) colour.set(a.id, colourOf(s.group.id, s.at));
  }
  const free = apps.filter((a) => !dock.includes(a.id));

  return (
    <Paper withBorder p="md">
      <Stack gap="sm">
        <div>
          <Text fw={600}>Dock</Text>
          <Text size="sm" c="dimmed">
            The apps kept in the dock beside Settings and Apps, in order.
          </Text>
        </div>
        <IconFontFace />
        <Paper p="xs" radius="xl" bg="var(--mantine-color-dark-8)" aria-label="Preview of the dock">
          <Group gap={6} justify="center" wrap="wrap">
            <Fixed icon={IconSettings} label="Settings" />
            <Fixed icon={IconLayoutGrid} label="Apps" />
            {shown.map((a) => (
              <Tooltip key={a.id} label={a.label}>
                <div>
                  <AppIcon app={a} colour={colour.get(a.id) ?? "gray"} />
                </div>
              </Tooltip>
            ))}
            <Fixed icon={IconMoon} label="Sleep" />
          </Group>
        </Paper>
        {shown.length === 0 && (
          <Text size="sm" c="dimmed">
            No apps in the dock.
          </Text>
        )}
        {shown.map((a, i) => (
          <Group key={a.id} gap="xs" wrap="nowrap">
            <ActionIcon variant="subtle" onClick={() => onDock(swapped(dock, dock.indexOf(a.id), -1))} disabled={i === 0} aria-label={`Move ${a.label} up`}>
              <IconArrowUp size={16} />
            </ActionIcon>
            <ActionIcon
              variant="subtle"
              onClick={() => onDock(swapped(dock, dock.indexOf(a.id), 1))}
              disabled={i === shown.length - 1}
              aria-label={`Move ${a.label} down`}
            >
              <IconArrowDown size={16} />
            </ActionIcon>
            <Text style={{ flex: 1 }}>{a.label}</Text>
            <Tooltip label="Take out of the dock">
              <ActionIcon variant="subtle" color="red" onClick={() => onDock(dock.filter((id) => id !== a.id))} aria-label={`Take ${a.label} out of the dock`}>
                <IconTrash size={16} />
              </ActionIcon>
            </Tooltip>
          </Group>
        ))}
        <Select
          placeholder="Add an app to the dock"
          data={free.map((a) => ({ value: a.id, label: a.label }))}
          value={adding}
          onChange={(id) => {
            if (id) onDock([...dock, id]);
            setAdding(null);
          }}
          disabled={free.length === 0}
          searchable
          comboboxProps={{ withinPortal: true }}
          aria-label="Add an app to the dock"
        />
      </Stack>
    </Paper>
  );
}
