import { Fragment, useEffect, useState, type ReactNode } from "react";
import { Alert, Divider, Group, Paper, Stack, Tabs, Text, ThemeIcon, Title } from "@mantine/core";
import { IconInfoCircle } from "@tabler/icons-react";
import { notifications } from "./notify";
import { FieldRow } from "./Field";
import { groupID, type Group as SettingsGroup, type Section } from "./sections";
import type { Field } from "./api";

type Props = {
  section: Section;
  focus: string;
  change: (domain: string, name: string, value: string) => Promise<void>;
  extra?: ReactNode;
  // extras puts something beside a field's control, such as buttons to play a sound.
  extras?: (domain: string, field: Field) => ReactNode;
  // restartNeeded is whether changes wait on a restart, for notes that say so.
  restartNeeded?: boolean;
};

// tabFor names the tab a sidebar link or a search result points into, or "" for neither.
export function tabFor(section: Section, focus: string): string {
  if (!focus) return "";
  for (const [i, g] of section.groups.entries()) {
    if (!g.title) continue;
    const id = groupID(section.slug, i);
    if (focus === id || g.entries.some(({ field }) => field.id === focus)) return id;
  }
  return "";
}

export function Settings({ section, focus, change, extra, extras, restartNeeded }: Props) {
  const showNote = !!section.note && (!section.noteOnRestart || !!restartNeeded);
  const top = section.groups.filter((g) => !g.title);
  const titled = section.groups.map((g, i) => ({ g, i })).filter(({ g }) => !!g.title);
  const first = groupID(section.slug, titled[0]?.i ?? 0);
  const [tab, setTab] = useState(() => tabFor(section, focus) || first);
  useEffect(() => setTab(tabFor(section, focus) || first), [section.key, focus]);

  const rows = (g: SettingsGroup) => (
    <Paper withBorder>
      {g.entries.map(({ domain, field }, i) => (
        <Fragment key={`${domain}.${field.name}`}>
          {i > 0 && <Divider />}
          <div id={`f-${field.id}`} className="ct-row" data-focus={focus === field.id || undefined}>
            <FieldRow
              field={field}
              extra={extras?.(domain, field)}
              onChange={(v) =>
                change(domain, field.name, v).catch((e: Error) => notifications.error(e.message))
              }
            />
          </div>
        </Fragment>
      ))}
    </Paper>
  );

  return (
    <Stack gap="lg" maw={760}>
      <Group gap="sm">
        <ThemeIcon variant="light" size="lg" radius="md">
          <section.icon size={20} stroke={1.6} />
        </ThemeIcon>
        <Title order={3}>{section.title}</Title>
      </Group>
      {showNote && (
        <Alert variant="light" color="yellow" icon={<IconInfoCircle size={18} />}>
          {section.note}
        </Alert>
      )}
      {extra}
      {top.map((g, i) => (
        <Fragment key={`top-${i}`}>{rows(g)}</Fragment>
      ))}
      {titled.length < 2 ? (
        titled.map(({ g, i }) => (
          <Stack key={g.title} gap={6} id={groupID(section.slug, i)} style={{ scrollMarginTop: 72 }}>
            <Text size="xs" fw={700} c="dimmed" tt="uppercase" lts={0.6} px={4}>
              {g.title}
            </Text>
            {rows(g)}
          </Stack>
        ))
      ) : (
        <Tabs
          value={tab}
          onChange={(v) => v && setTab(v)}
          keepMounted
          keepMountedMode="display-none"
          variant="pills"
        >
          {/* Many groups wrap onto more rows rather than scrolling out of sight. */}
          <Tabs.List style={{ flexWrap: "wrap", rowGap: 6 }}>
            {titled.map(({ g, i }) => (
              <Tabs.Tab key={g.title} value={groupID(section.slug, i)} style={{ whiteSpace: "nowrap" }}>
                {g.title}
              </Tabs.Tab>
            ))}
          </Tabs.List>
          {titled.map(({ g, i }) => (
            <Tabs.Panel key={g.title} value={groupID(section.slug, i)} pt="md">
              <div id={groupID(section.slug, i)} style={{ scrollMarginTop: 72 }}>
                {rows(g)}
              </div>
            </Tabs.Panel>
          ))}
        </Tabs>
      )}
    </Stack>
  );
}
