import { Group, Paper, Stack, Text, Tooltip } from "@mantine/core";
import type { AppGroup, GroupedApp } from "./api";
import { AppIcon, IconFontFace } from "./AppIcon";

export { initials } from "./AppIcon";

const builtinColours: Record<string, string> = {
  home: "blue",
  everyday: "yellow",
  listen: "grape",
  watch: "red",
  more: "gray",
};
const cycle = ["blue", "grape", "green", "yellow", "red"];

// colourOf is a group's colour, as the device gives it.
export function colourOf(id: string, at: number): string {
  return builtinColours[id] ?? cycle[at % cycle.length];
}


// placed puts each app in a group as the device does: where it was moved, else its own
// group, else More, else the last group.
export function placed(groups: AppGroup[], apps: GroupedApp[], now: Record<string, string>) {
  const ids = new Set(groups.map((g) => g.id));
  const into = (app: GroupedApp) =>
    [now[app.id], app.own, "more"].find((g) => g && ids.has(g)) ?? groups[groups.length - 1]?.id;
  return groups
    .map((g, at) => ({ group: g, at, apps: apps.filter((a) => into(a) === g.id) }))
    .filter((s) => s.apps.length > 0);
}

// AppsPreview is a small likeness of the device's Apps screen.
export function AppsPreview({
  groups,
  apps,
  now,
}: {
  groups: AppGroup[];
  apps: GroupedApp[];
  now: Record<string, string>;
}) {
  const sections = placed(groups, apps, now);
  return (
    <Paper withBorder p="md" bg="var(--mantine-color-dark-8)" aria-label="Preview of the Apps screen">
      <IconFontFace />
      <Stack gap="xs">
        <Text fw={700} fz="lg" c="white">
          Apps
        </Text>
        {sections.length === 0 && (
          <Text size="sm" c="dimmed">
            No apps
          </Text>
        )}
        {sections.map(({ group, at, apps }) => (
          <Stack key={group.id || `new-${at}`} gap={4}>
            <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6}>
              {group.name || group.label}
            </Text>
            <Group gap={8}>
              {apps.map((app) => (
                <Tooltip key={app.id} label={app.label}>
                  <Stack gap={2} align="center" w={48}>
                    <AppIcon app={app} colour={colourOf(group.id, at)} />
                    <Text size="10px" c="gray.4" truncate maw={48}>
                      {app.label}
                    </Text>
                  </Stack>
                </Tooltip>
              ))}
            </Group>
          </Stack>
        ))}
      </Stack>
    </Paper>
  );
}
