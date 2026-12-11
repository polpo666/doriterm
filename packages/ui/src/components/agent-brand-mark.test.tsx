import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentBrandMark } from "./agent-brand-mark.tsx";

describe("AgentBrandMark", () => {
  test("uses decorative colour images for tab agents", () => {
    for (const kind of ["claude", "antigravity", "codex"]) {
      const markup = renderToStaticMarkup(<AgentBrandMark kind={kind} decorative />);
      expect(markup).toContain(`data-agent-mark="${kind}"`);
      expect(markup).toContain(`${kind}-color.svg`);
      expect(markup).toContain('alt=""');
    }
  });

  test("keeps the existing decorative shell icon when no colour image exists", () => {
    const markup = renderToStaticMarkup(<AgentBrandMark kind="shell" decorative />);
    expect(markup).toContain('data-agent-mark="shell"');
    expect(markup).toContain('aria-hidden="true"');
    expect(markup).not.toContain("<img");
  });
});
