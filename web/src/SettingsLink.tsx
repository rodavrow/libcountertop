import { NavLink } from "@mantine/core";
import { type Section } from "./sections";

type Props = {
  section: Section;
  active: boolean;
  go: (slug: string, target?: string) => void;
};

// A section is one link; its groups are tabs on the section's page.
export function SettingsLink({ section: s, active, go }: Props) {
  return (
    <NavLink
      label={s.title}
      leftSection={<s.icon size={18} stroke={1.6} />}
      active={active}
      onClick={() => go(s.slug)}
    />
  );
}
