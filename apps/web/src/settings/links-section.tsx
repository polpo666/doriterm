import { SegmentedControl, SettingRow } from "@doriface/ui";
import {
  LINK_KINDS,
  LINK_TARGETS,
  linkTargetStore,
  targetLabel,
  useLinkTargets,
  type LinkKind,
  type LinkTarget,
} from "../links/link-targets.ts";

const KIND_TEXT: Readonly<Record<LinkKind, { readonly title: string; readonly description: string }>> = {
  web: {
    title: "Web links",
    description: "http and https links a terminal prints, opened with Cmd or Ctrl and a click.",
  },
  email: { title: "Email addresses", description: "mailto links a terminal prints." },
  file: {
    title: "File paths",
    description: "Paths like /home/me/report.pdf or ~/notes.md, opened on the terminal's machine.",
  },
};

/**
 * Where each kind of link opens on this device (#3091). A tap on a touch screen always asks, since a finger has no
 * modifier to tell opening a link from placing the cursor.
 */
export function LinksSection() {
  const targets = useLinkTargets();
  return (
    <>
      {LINK_KINDS.map((kind) => (
        <SettingRow
          key={kind}
          title={KIND_TEXT[kind].title}
          description={KIND_TEXT[kind].description}
          control={
            <SegmentedControl<LinkTarget>
              label={`${KIND_TEXT[kind].title} open in`}
              options={LINK_TARGETS.map((value) => ({ value, label: targetLabel(kind, value) }))}
              value={targets[kind]}
              onValueChange={(target) => linkTargetStore.set(kind, target)}
            />
          }
        />
      ))}
    </>
  );
}
