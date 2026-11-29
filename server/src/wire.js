// What goes down the wire to the display. The display keeps no picture in
// memory; it paints each message straight onto the glass. So a change is
// sent as the rectangles that differ from what the display already shows.
//
// One message (binary, at most MAX_MESSAGE bytes):
//   byte 0      1 = pixels follow one by one, 2 = pixels follow as runs
//   bytes 1..4  x, y, width, height of the rectangle
//   then        mode 1: two bytes per pixel (RGB565, high byte first)
//               mode 2: runs of [count 1..255][high byte][low byte]
// Pixels fill the rectangle row by row. A run never crosses a row.

import { SIZE } from "./cards.js";

export const MAX_MESSAGE = 1000;
const HEADER = 5;
const RAW = 1;
const RUNS = 2;

function rowRuns(pixels, y, x0, x1) {
  const runs = [];
  let colour = pixels[y * SIZE + x0];
  let count = 1;
  for (let x = x0 + 1; x <= x1; x++) {
    const next = pixels[y * SIZE + x];
    if (next === colour && count < 255) count++;
    else {
      runs.push(count, colour >> 8, colour & 0xff);
      colour = next;
      count = 1;
    }
  }
  runs.push(count, colour >> 8, colour & 0xff);
  return runs;
}

function piece(pixels, x0, x1, yFrom, yTo, runs) {
  const width = x1 - x0 + 1;
  const rawLength = width * (yTo - yFrom + 1) * 2;
  const head = [0, x0, yFrom, width, yTo - yFrom + 1];
  if (runs.length <= rawLength) {
    head[0] = RUNS;
    return Buffer.from([...head, ...runs]);
  }
  head[0] = RAW;
  const message = Buffer.alloc(HEADER + rawLength);
  Buffer.from(head).copy(message);
  let at = HEADER;
  for (let y = yFrom; y <= yTo; y++) {
    for (let x = x0; x <= x1; x++) {
      message.writeUInt16BE(pixels[y * SIZE + x], at);
      at += 2;
    }
  }
  return message;
}

// The messages that turn a display showing `shown` (null: unknown, send
// everything) into one showing `wanted`.
export function update(shown, wanted) {
  const messages = [];
  let y = 0;
  while (y < SIZE) {
    // The next band of rows that differ...
    const differs = (row) => {
      if (!shown) return true;
      for (let i = row * SIZE; i < (row + 1) * SIZE; i++) if (shown[i] !== wanted[i]) return true;
      return false;
    };
    if (!differs(y)) {
      y++;
      continue;
    }
    let end = y;
    while (end + 1 < SIZE && differs(end + 1)) end++;
    // ...and the columns within which they do.
    let x0 = 0;
    let x1 = SIZE - 1;
    if (shown) {
      const columnDiffers = (x) => {
        for (let row = y; row <= end; row++) if (shown[row * SIZE + x] !== wanted[row * SIZE + x]) return true;
        return false;
      };
      while (!columnDiffers(x0)) x0++;
      while (!columnDiffers(x1)) x1--;
    }
    // Cut the band into messages of as many rows as fit.
    const rawRow = (x1 - x0 + 1) * 2;
    let from = y;
    let runs = [];
    for (let row = y; row <= end; row++) {
      const more = rowRuns(wanted, row, x0, x1);
      const rows = row - from + 1;
      const size = Math.min(runs.length + more.length, rows * rawRow);
      if (row > from && HEADER + size > MAX_MESSAGE) {
        messages.push(piece(wanted, x0, x1, from, row - 1, runs));
        from = row;
        runs = more;
      } else {
        runs = runs.concat(more);
      }
    }
    messages.push(piece(wanted, x0, x1, from, end, runs));
    y = end + 1;
  }
  return messages;
}

// What a display does with a message: paints it onto `glass`. Used by the
// tests and by the pretend display.
export function paint(glass, message) {
  const [mode, x0, y0, width, height] = message;
  let at = HEADER;
  let left = 0;
  let colour = 0;
  for (let y = y0; y < y0 + height; y++) {
    for (let x = x0; x < x0 + width; x++) {
      if (mode === RAW) {
        colour = message.readUInt16BE(at);
        at += 2;
      } else {
        if (left === 0) {
          left = message[at];
          colour = message.readUInt16BE(at + 1);
          at += 3;
        }
        left--;
      }
      glass[y * SIZE + x] = colour;
    }
  }
  if (at !== message.length || left !== 0) throw new Error("message does not fill its rectangle exactly");
}
