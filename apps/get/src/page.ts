/** The download page `/` answers a browser with: every `/dl/` link, the visitor's platform first. */

interface Link {
  readonly key: string;
  readonly label: string;
}

interface Section {
  readonly id: "mac" | "linux";
  readonly title: string;
  readonly links: readonly Link[];
}

const SECTIONS: readonly Section[] = [
  {
    id: "mac",
    title: "macOS",
    links: [
      { key: "host-mac-arm64", label: "Host for Apple silicon" },
      { key: "host-mac-x64", label: "Host for Intel" },
    ],
  },
  {
    id: "linux",
    title: "Linux",
    links: [
      { key: "host-linux-x64", label: "Host for x64" },
      { key: "host-linux-arm64", label: "Host for ARM64" },
    ],
  },
];

const escapeHtml = (value: string): string =>
  value.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");

/** The platform a browser's user agent names, read for the page's order only and never kept. */
export function platformOf(userAgent: string): Section["id"] | null {
  if (/Macintosh|Mac OS X/.test(userAgent)) return "mac";
  if (/Linux|X11/.test(userAgent) && !/Android/.test(userAgent)) return "linux";
  return null;
}

export function downloadPage(origin: string, version: string | null, userAgent: string): string {
  const first = platformOf(userAgent);
  const sections = SECTIONS.toSorted((a, b) => Number(b.id === first) - Number(a.id === first));
  const list = sections
    .map(
      (section) =>
        `<section><h2>${section.title}</h2><ul>${section.links
          .map((link) => `<li><a href="/dl/${link.key}">${escapeHtml(link.label)}</a></li>`)
          .join("")}</ul></section>`,
    )
    .join("");
  const title = version === null ? "Download Doriterm" : `Download Doriterm ${escapeHtml(version)}`;
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${title}</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;max-width:40rem;margin:3rem auto;padding:0 1rem;color:#1a1a1a;background:#fafafa}
@media (prefers-color-scheme:dark){body{color:#e8e8e8;background:#141414}a{color:#8ab4ff}}
h1{font-size:1.6rem}h2{font-size:1.1rem;margin-top:1.6rem}code{font-size:.95em}pre{overflow-x:auto}
</style>
</head>
<body>
<h1>${title}</h1>
${list}
<section><h2>The host, on Linux or macOS</h2><pre><code>curl -fsSL ${escapeHtml(origin)} | sh</code></pre></section>
<section><h2>Other files</h2><ul>
<li><a href="/dl/web.zip">The web app (.zip)</a></li>
<li><a href="/dl/SHA256SUMS.txt">SHA256SUMS.txt</a></li>
<li><a href="https://github.com/sisyphuslabs/doriterm/releases">Every release on GitHub</a></li>
</ul></section>
</body>
</html>
`;
}
