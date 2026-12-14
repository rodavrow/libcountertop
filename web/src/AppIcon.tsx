import type { GroupedApp } from "./api";

// iconFont is the device's own icon font, which the previews draw app glyphs with.
const iconFont = "CountertopIcons";

// IconFontFace declares the device's icon font once, for every preview on the page.
export function IconFontFace() {
  return (
    <style>{`@font-face { font-family: "${iconFont}"; src: url("/api/v1/appgroups/font") format("truetype"); font-display: block; }`}</style>
  );
}

// initials stand in for an app's icon when it has none: two letters from its name.
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length >= 2) return (words[0][0] + words[1][0]).toUpperCase();
  return (words[0] ?? "?").slice(0, 2);
}

// AppIcon is an app's icon as the device draws it, on a tile in its group's colour.
export function AppIcon({ app, colour, size = 34 }: { app: GroupedApp; colour: string; size?: number }) {
  const ink = `var(--mantine-color-${colour}-light-color)`;
  const face = app.svg ? (
    <span
      aria-hidden
      style={{ width: size * 0.56, height: size * 0.56, display: "flex", color: ink }}
      dangerouslySetInnerHTML={{ __html: app.svg }}
    />
  ) : app.glyph ? (
    <span aria-hidden style={{ fontFamily: iconFont, fontSize: size * 0.56, lineHeight: 1, color: ink }}>
      {app.glyph}
    </span>
  ) : (
    <span style={{ fontWeight: 700, fontSize: size * 0.35, color: ink }}>{initials(app.label)}</span>
  );
  return (
    <div
      role="img"
      aria-label={app.label}
      style={{
        width: size,
        height: size,
        borderRadius: size * 0.26,
        display: "flex",
        alignItems: "center",
        justifyContent: "center",
        background: `var(--mantine-color-${colour}-light)`,
        overflow: "hidden",
      }}
    >
      {face}
    </div>
  );
}
