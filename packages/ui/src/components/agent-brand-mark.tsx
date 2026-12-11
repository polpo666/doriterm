import { AgentMark, type AgentMarkProps } from "./agent-mark.tsx";
import { AGENT_MARKS } from "./agent-marks.ts";

/** Lobe Icons' colour marks, served as local files so SVG gradients and masks stay isolated per image. */
const COLOR_MARKS: Readonly<Record<string, string>> = {
  claude: new URL("./agent-icons/claude-color.svg?no-inline", import.meta.url).href,
  codex: new URL("./agent-icons/codex-color.svg?no-inline", import.meta.url).href,
  antigravity: new URL("./agent-icons/antigravity-color.svg?no-inline", import.meta.url).href,
  gemini: new URL("./agent-icons/gemini-color.svg?no-inline", import.meta.url).href,
  amp: new URL("./agent-icons/amp-color.svg?no-inline", import.meta.url).href,
  kimi: new URL("./agent-icons/kimi-color.svg?no-inline", import.meta.url).href,
  qwen: new URL("./agent-icons/qwen-color.svg?no-inline", import.meta.url).href,
};

/** Product icon with a colour asset where available, otherwise the existing mark. */
export function AgentBrandMark({ kind, size = 14, className = "", decorative = false }: AgentMarkProps) {
  const src = COLOR_MARKS[kind];
  const entry = AGENT_MARKS[kind];
  if (src === undefined || entry === undefined)
    return <AgentMark kind={kind} size={size} className={className} decorative={decorative} />;
  return (
    <img
      src={src}
      alt={decorative ? "" : entry.label}
      data-agent-mark={kind}
      width={size}
      height={size}
      className={className}
    />
  );
}
