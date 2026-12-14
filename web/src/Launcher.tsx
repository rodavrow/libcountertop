import { Fragment, useCallback, useEffect, useState } from "react";
import { Divider, Group, Paper, Stack, Tabs, ThemeIcon, Title } from "@mantine/core";
import { api, type AppGroup, type Field, type GroupedApp, type NamedColor } from "./api";
import { edited, GroupsEditor } from "./AppGroups";
import { AppsPreview } from "./AppsPreview";
import { DockEditor } from "./DockEditor";
import { FieldRow } from "./Field";
import { notifications } from "./notify";
import type { Section } from "./sections";

// Fields the page edits another way, or not at all: the dock has its editor, and the
// order is the device's own, set by dragging on the Apps screen.
export function shown(domain: string, field: Field): boolean {
  return !(domain === "apps" && (field.name === "dock" || field.name === "order"));
}

// placements is each app's group now, from the section's per-app rows.
export function placements(section: Section): Record<string, string> {
  const out: Record<string, string> = {};
  for (const g of section.groups) {
    for (const { domain, field } of g.entries) {
      if (domain === "appsections") out[field.name] = field.value;
    }
  }
  return out;
}

type Props = {
  section: Section;
  focus: string;
  change: (domain: string, name: string, value: string) => Promise<void>;
  dock: string[];
  onSaved: () => void;
};

// Launcher is the Dock and App Launcher page: a tab for each, sharing the apps and groups.
export function Launcher({ section, focus, change, dock, onSaved }: Props) {
  const [saved, setSaved] = useState<AppGroup[]>([]);
  const [list, setList] = useState<AppGroup[]>([]);
  const [apps, setApps] = useState<GroupedApp[]>([]);
  const [palette, setPalette] = useState<NamedColor[]>([]);
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState("launcher");

  const load = useCallback(() => {
    api.appGroups().then(
      (r) => {
        setSaved(r.groups);
        setList(r.groups);
        setApps(r.apps ?? []);
        setPalette(r.palette ?? []);
      },
      (e: Error) => notifications.error(e.message),
    );
  }, []);
  useEffect(load, [load]);
  useEffect(() => {
    if (focus) setTab("launcher");
  }, [focus]);

  const done = (p: Promise<void>) => {
    setBusy(true);
    p.then(
      () => {
        load();
        onSaved();
      },
      (e: Error) => notifications.error(e.message),
    ).finally(() => setBusy(false));
  };

  const now = placements(section);
  const rows = section.groups.flatMap((g) => g.entries).filter(({ domain, field }) => shown(domain, field));

  return (
    <Stack gap="lg" maw={760}>
      <Group gap="sm">
        <ThemeIcon variant="light" size="lg" radius="md">
          <section.icon size={20} stroke={1.6} />
        </ThemeIcon>
        <Title order={3}>{section.title}</Title>
      </Group>
      <Tabs value={tab} onChange={(v) => v && setTab(v)} keepMounted keepMountedMode="display-none" variant="pills">
        <Tabs.List>
          <Tabs.Tab value="launcher">App Launcher</Tabs.Tab>
          <Tabs.Tab value="dock">Dock</Tabs.Tab>
        </Tabs.List>
        <Tabs.Panel value="launcher" pt="md">
          <Stack gap="lg">
            <AppsPreview groups={list} apps={apps} now={now} />
            <GroupsEditor
              list={list}
              setList={setList}
              palette={palette}
              changed={edited(saved, list)}
              busy={busy}
              onSave={() =>
                done(api.setAppGroups(list.map((g) => ({ id: g.id, name: g.name ?? "", color: g.color ?? "" }))))
              }
              onReset={() => done(api.resetAppGroups())}
            />
            {rows.length > 0 && (
              <Paper withBorder>
                {rows.map(({ domain, field }, i) => (
                  <Fragment key={`${domain}.${field.name}`}>
                    {i > 0 && <Divider />}
                    <div id={`f-${field.id}`} className="ct-row" data-focus={focus === field.id || undefined}>
                      <FieldRow
                        field={field}
                        onChange={(v) =>
                          change(domain, field.name, v).catch((e: Error) => notifications.error(e.message))
                        }
                      />
                    </div>
                  </Fragment>
                ))}
              </Paper>
            )}
          </Stack>
        </Tabs.Panel>
        <Tabs.Panel value="dock" pt="md">
          <DockEditor
            dock={dock}
            apps={apps}
            groups={saved}
            now={now}
            onDock={(ids) => {
              change("apps", "dock", ids.join(",")).catch((e: Error) => notifications.error(e.message));
            }}
          />
        </Tabs.Panel>
      </Tabs>
    </Stack>
  );
}
