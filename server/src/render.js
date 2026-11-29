// Turns an SVG picture into what the display needs: 240 x 240 pixels with
// 16 bits each, and a PNG of the same for people and for Claude to look at.

import { existsSync } from "node:fs";
import { Resvg } from "@resvg/resvg-js";
import { SIZE } from "./cards.js";

// On Linux the fonts are not found unless their folder is named.
const FONT_DIRS = ["/usr/share/fonts", "/usr/local/share/fonts"].filter((dir) => existsSync(dir));
const OPTIONS = {
  fitTo: { mode: "width", value: SIZE },
  background: "#000000",
  font: { loadSystemFonts: true, fontDirs: FONT_DIRS, defaultFontFamily: "Inter" },
};

// The pixels outside the round window are never seen; they are made black so
// that they cost nothing to send.
const INSIDE = new Uint8Array(SIZE * SIZE);
for (let y = 0; y < SIZE; y++) {
  for (let x = 0; x < SIZE; x++) {
    const dx = x - 119.5;
    const dy = y - 119.5;
    INSIDE[y * SIZE + x] = dx * dx + dy * dy <= 120.5 * 120.5 ? 1 : 0;
  }
}

// Returns { pixels: Uint16Array(240 * 240) in RGB565, png: Buffer }.
export function render(svg) {
  const picture = new Resvg(svg, OPTIONS).render();
  const { width, height, pixels: rgba } = picture;
  const pixels = new Uint16Array(SIZE * SIZE);
  // A picture that is not square is centred; what sticks out is cut off.
  const left = Math.floor((width - SIZE) / 2);
  const top = Math.floor((height - SIZE) / 2);
  for (let y = 0; y < SIZE; y++) {
    const fromY = y + top;
    if (fromY < 0 || fromY >= height) continue;
    for (let x = 0; x < SIZE; x++) {
      const fromX = x + left;
      if (fromX < 0 || fromX >= width || !INSIDE[y * SIZE + x]) continue;
      const at = (fromY * width + fromX) * 4;
      pixels[y * SIZE + x] = ((rgba[at] & 0xf8) << 8) | ((rgba[at + 1] & 0xfc) << 3) | (rgba[at + 2] >> 3);
    }
  }
  return { pixels, png: Buffer.from(picture.asPng()) };
}
