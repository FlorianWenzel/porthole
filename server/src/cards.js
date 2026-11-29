// Cards: the ready-made things the display can show. Each one becomes an SVG
// picture of 240 x 240, of which the display shows the inscribed circle.

export const SIZE = 240;
const FONT = "Inter, 'Helvetica Neue', 'DejaVu Sans', Arial, sans-serif";
const BACKGROUND = "#0b0f14";
const TEXT = "#f1f5f9";
const DIM = "#94a3b8";

export const STATES = {
  working: { colour: "#3b82f6", icon: "dots" },
  waiting: { colour: "#f59e0b", icon: "question" },
  done: { colour: "#22c55e", icon: "tick" },
  error: { colour: "#ef4444", icon: "cross" },
  idle: { colour: "#64748b", icon: "dash" },
};

export const COLOURS = {
  blue: "#3b82f6",
  amber: "#f59e0b",
  green: "#22c55e",
  red: "#ef4444",
  grey: "#64748b",
  purple: "#a855f7",
  cyan: "#06b6d4",
  white: "#f1f5f9",
};

export function escapeXml(text) {
  return String(text).replace(/[<>&"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

// A named colour or "#rrggbb"; anything else gives the fallback.
export function colourOf(input, fallback) {
  if (typeof input !== "string") return fallback;
  if (COLOURS[input]) return COLOURS[input];
  return /^#[0-9a-fA-F]{6}$/.test(input) ? input : fallback;
}

// Breaks text into lines of at most `width` characters, at most `maxLines`
// of them; what does not fit ends in an ellipsis.
export function wrap(text, width, maxLines) {
  const words = String(text).trim().split(/\s+/).filter(Boolean);
  const lines = [];
  let line = "";
  for (let word of words) {
    while (word.length > width) {
      // A word longer than a line is cut.
      const room = width - (line ? line.length + 1 : 0);
      if (room < 2) {
        lines.push(line);
        line = "";
        continue;
      }
      line = line ? `${line} ${word.slice(0, room)}` : word.slice(0, room);
      word = word.slice(room);
      lines.push(line);
      line = "";
    }
    if (!line) line = word;
    else if (line.length + 1 + word.length <= width) line += ` ${word}`;
    else {
      lines.push(line);
      line = word;
    }
  }
  if (line) lines.push(line);
  if (lines.length > maxLines) {
    const kept = lines.slice(0, maxLines);
    kept[maxLines - 1] = `${kept[maxLines - 1].slice(0, Math.max(1, width - 1))}…`;
    return kept;
  }
  return lines;
}

// How many characters of this font size fit across `pixels`.
function charsThatFit(pixels, fontSize) {
  return Math.max(1, Math.floor(pixels / (fontSize * 0.56)));
}

function page(inner) {
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" width="${SIZE}" height="${SIZE}" viewBox="0 0 ${SIZE} ${SIZE}" font-family="${FONT}">` +
    `<rect width="${SIZE}" height="${SIZE}" fill="${BACKGROUND}"/>${inner}</svg>`
  );
}

function lines(texts, { y, size, fill, weight = 400, gap = 1.25 }) {
  return texts
    .map(
      (text, i) =>
        `<text x="120" y="${y + i * size * gap}" text-anchor="middle" font-size="${size}" font-weight="${weight}" fill="${fill}">${escapeXml(text)}</text>`,
    )
    .join("");
}

function ring(colour, width = 10, opacity = 1) {
  return `<circle cx="120" cy="120" r="${120 - width / 2}" fill="none" stroke="${colour}" stroke-width="${width}" opacity="${opacity}"/>`;
}

// Part of a ring, clockwise from the top, for a share of 0..1.
function arc(share, colour, width = 14) {
  const r = 120 - width / 2 - 2;
  if (share >= 0.999) return `<circle cx="120" cy="120" r="${r}" fill="none" stroke="${colour}" stroke-width="${width}"/>`;
  if (share <= 0) return "";
  const angle = share * 2 * Math.PI;
  const x = 120 + r * Math.sin(angle);
  const y = 120 - r * Math.cos(angle);
  return (
    `<path d="M120 ${120 - r} A${r} ${r} 0 ${share > 0.5 ? 1 : 0} 1 ${x.toFixed(2)} ${y.toFixed(2)}" ` +
    `fill="none" stroke="${colour}" stroke-width="${width}" stroke-linecap="round"/>`
  );
}

function icon(name, colour, step) {
  const stroke = `fill="none" stroke="${colour}" stroke-width="9" stroke-linecap="round" stroke-linejoin="round"`;
  switch (name) {
    case "tick":
      return `<path d="M96 62 L113 79 L146 44" ${stroke}/>`;
    case "cross":
      return `<path d="M100 42 L140 82 M140 42 L100 82" ${stroke}/>`;
    case "question":
      return `<text x="120" y="84" text-anchor="middle" font-size="64" font-weight="700" fill="${colour}">?</text>`;
    case "dash":
      return `<path d="M98 62 L142 62" ${stroke}/>`;
    default: // dots; with a step, one of them is lit in turn
      return [96, 120, 144]
        .map((x, i) => {
          const lit = step === undefined || i === step % 3;
          return `<circle cx="${x}" cy="62" r="${lit ? 8 : 6}" fill="${colour}" opacity="${lit ? 1 : 0.35}"/>`;
        })
        .join("");
  }
}

function status({ state = "working", title = "", detail = "", step }) {
  const look = STATES[state] ?? STATES.working;
  const titleSize = title.length > 12 ? 22 : 28;
  const titleLines = wrap(title, charsThatFit(190, titleSize), 2);
  const detailY = 128 + titleLines.length * titleSize * 1.2;
  const detailLines = wrap(detail, charsThatFit(170, 16), 3 - titleLines.length + 1);
  return page(
    ring(look.colour) +
      icon(look.icon, look.colour, step) +
      lines(titleLines, { y: 124, size: titleSize, fill: TEXT, weight: 700, gap: 1.2 }) +
      lines(detailLines, { y: detailY, size: 16, fill: DIM }),
  );
}

function value({ value: number = "", label = "", unit = "", color }) {
  const text = String(number);
  const size = text.length <= 3 ? 96 : text.length <= 5 ? 68 : text.length <= 8 ? 44 : 30;
  const colour = colourOf(color, TEXT);
  return page(
    lines(wrap(label, charsThatFit(150, 18), 2), { y: 58, size: 18, fill: DIM }) +
      `<text x="120" y="${128 + size * 0.3}" text-anchor="middle" font-size="${size}" font-weight="700" fill="${colour}">${escapeXml(text)}</text>` +
      lines(wrap(unit, charsThatFit(140, 18), 1), { y: 196, size: 18, fill: DIM }),
  );
}

function progress({ percent = 0, label = "", color }) {
  const share = Math.min(100, Math.max(0, Number(percent) || 0)) / 100;
  const colour = colourOf(color, COLOURS.blue);
  return page(
    `<circle cx="120" cy="120" r="111" fill="none" stroke="#1e293b" stroke-width="14"/>` +
      arc(share, colour) +
      `<text x="120" y="134" text-anchor="middle" font-size="62" font-weight="700" fill="${TEXT}">${Math.round(share * 100)}<tspan font-size="28" fill="${DIM}">%</tspan></text>` +
      lines(wrap(label, charsThatFit(150, 16), 2), { y: 164, size: 16, fill: DIM }),
  );
}

function text({ text: words = "", color }) {
  const colour = colourOf(color, TEXT);
  // The largest size at which the text fits in the round window.
  for (const size of [40, 32, 26, 22, 18, 15]) {
    const maxLines = Math.floor(150 / (size * 1.25));
    const broken = wrap(words, charsThatFit(180, size), maxLines + 1);
    if (broken.length <= maxLines || size === 15) {
      const shown = broken.slice(0, maxLines);
      if (broken.length > maxLines) shown[maxLines - 1] = `${shown[maxLines - 1].slice(0, -1)}…`;
      const top = 120 - ((shown.length - 1) * size * 1.25) / 2 + size * 0.35;
      return page(lines(shown, { y: top, size, fill: colour, weight: 600 }));
    }
  }
}

// What the display shows when nobody has anything to say.
function clock({ now = Date.now(), timezone = "UTC" }) {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat("en-GB", {
      timeZone: timezone,
      hourCycle: "h23",
      weekday: "long",
      day: "numeric",
      month: "long",
      hour: "2-digit",
      minute: "2-digit",
    })
      .formatToParts(new Date(now))
      .map((part) => [part.type, part.value]),
  );
  // Seven spokes, like the helm the display sits in.
  const spokes = Array.from({ length: 7 }, (_, i) => {
    const angle = (i * 2 * Math.PI) / 7;
    const point = (r) => `${(120 + r * Math.sin(angle)).toFixed(1)} ${(120 - r * Math.cos(angle)).toFixed(1)}`;
    return `<path d="M${point(104)} L${point(116)}" stroke="#326ce5" stroke-width="6" stroke-linecap="round"/>`;
  }).join("");
  return page(
    spokes +
      `<text x="120" y="138" text-anchor="middle" font-size="68" font-weight="700" fill="${TEXT}">${parts.hour}:${parts.minute}</text>` +
      lines([parts.weekday], { y: 72, size: 18, fill: DIM }) +
      lines([`${parts.day} ${parts.month}`], { y: 176, size: 18, fill: DIM }),
  );
}

// A countdown: a ring that runs down and the time left in the middle.
function timer({ left = 0, of = 1, label = "", color }) {
  const seconds = Math.max(0, Math.ceil(left));
  const share = Math.min(1, Math.max(0, left / of));
  const colour = seconds <= 10 ? COLOURS.amber : colourOf(color, COLOURS.blue);
  const hours = Math.floor(seconds / 3600);
  const two = (n) => String(n).padStart(2, "0");
  const time = hours > 0 ? `${hours}:${two(Math.floor(seconds / 60) % 60)}:${two(seconds % 60)}` : `${Math.floor(seconds / 60)}:${two(seconds % 60)}`;
  const size = time.length > 5 ? 44 : 62;
  return page(
    `<circle cx="120" cy="120" r="111" fill="none" stroke="#1e293b" stroke-width="14"/>` +
      arc(share, colour) +
      `<text x="120" y="${120 + size * 0.36}" text-anchor="middle" font-size="${size}" font-weight="700" fill="${TEXT}">${time}</text>` +
      lines(wrap(label, charsThatFit(150, 16), 2), { y: 170, size: 16, fill: DIM }),
  );
}

// The end of a countdown; `step` makes it blink.
function timeup({ label = "", step = 0 }) {
  const bright = step % 2 === 0;
  return page(
    ring(COLOURS.amber, 14, bright ? 1 : 0.25) +
      lines(["Time's up"], { y: 124, size: 32, fill: bright ? TEXT : DIM, weight: 700 }) +
      lines(wrap(label, charsThatFit(160, 16), 2), { y: 156, size: 16, fill: DIM }),
  );
}

const MAKERS = { status, value, progress, text, clock, timer, timeup };
export const KINDS = ["status", "value", "progress", "text", "svg", "timer", "animation"];

// The SVG for a card; throws an Error with a message fit for the caller if
// the card is not one.
export function svgFor(card) {
  if (!card || typeof card !== "object") throw new Error("a card must be an object");
  if (card.kind === "svg") {
    if (typeof card.svg !== "string" || !/<svg[\s>]/.test(card.svg)) throw new Error("svg must be an SVG document");
    if (card.svg.length > 200_000) throw new Error("svg is too large (200 kB at most)");
    return card.svg;
  }
  const make = MAKERS[card.kind];
  if (!make) throw new Error(`unknown kind "${card.kind}"; use one of ${KINDS.join(", ")}`);
  return make(card);
}
