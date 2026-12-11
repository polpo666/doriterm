// Renders every doriface icon raster from the SVG sources in ../brand: bun scripts/icons.ts
// The brand SVGs are the only source; nothing here is hand-exported. Outputs: the web favicons, PWA and
import { chromium } from "@playwright/test";
import { copyFile } from "node:fs/promises";
import { join } from "node:path";

const BRAND = join(import.meta.dir, "../brand");
const PUBLIC = join(import.meta.dir, "../public");

const icon = await Bun.file(join(BRAND, "doriterm-icon.svg")).text();
const small = await Bun.file(join(BRAND, "doriterm-icon-small.svg")).text();

/** The tile colour and the art group of a brand icon, so the art can be re-framed. */
function parts(svg: string): { tile: string; art: string } {
  const tile = /<path id="tile" fill="(#[0-9A-Fa-f]{6})"/.exec(svg)?.[1];
  const art = /<g id="art">[\s\S]*?<\/g>/.exec(svg)?.[0];
  if (tile === undefined || art === undefined) throw new Error("brand icon lacks its tile or art group");
  return { tile, art };
}

/** The art on a full-bleed square, scaled about the centre: maskable and touch icons (the platform masks them). */
function fullBleed(svg: string, scale: number): string {
  const { tile, art } = parts(svg);
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024"><rect width="1024" height="1024" fill="${tile}"/><g transform="translate(512 512) scale(${scale}) translate(-512 -512)">${art}</g></svg>`;
}

/** The tile inset on Apple's icon grid (an 824 px body on a 1024 px canvas), for the macOS icns. */
const maskable = fullBleed(icon, 0.7);
const touch = fullBleed(icon, 0.86);

const browser = await chromium.launch();
async function png(svg: string, size: number): Promise<Uint8Array> {
  const page = await browser.newPage({ viewport: { width: size, height: size } });
  await page.setContent(
    `<body style="margin:0">${svg.replace("<svg ", `<svg width="${size}" height="${size}" `)}</body>`,
  );
  const shot = await page.screenshot({ omitBackground: true });
  await page.close();
  return shot;
}

await copyFile(join(BRAND, "doriterm-icon.svg"), join(PUBLIC, "icon.svg"));
await copyFile(join(BRAND, "doriterm-icon-small.svg"), join(PUBLIC, "favicon.svg"));

const [f16, f32, i192, i512, mask192, mask512, touch180] = await Promise.all([
  png(small, 16),
  png(small, 32),
  png(icon, 192),
  png(icon, 512),
  png(maskable, 192),
  png(maskable, 512),
  png(touch, 180),
]);
await browser.close();

await Promise.all([
  Bun.write(join(PUBLIC, "favicon-16.png"), f16),
  Bun.write(join(PUBLIC, "favicon-32.png"), f32),
  Bun.write(join(PUBLIC, "icon-192.png"), i192),
  Bun.write(join(PUBLIC, "icon-512.png"), i512),
  Bun.write(join(PUBLIC, "icon-maskable-192.png"), mask192),
  Bun.write(join(PUBLIC, "icon-maskable-512.png"), mask512),
  Bun.write(join(PUBLIC, "apple-touch-icon.png"), touch180),
]);
