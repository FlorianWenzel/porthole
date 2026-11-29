// The tools Claude gets for the display, as an MCP server.

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { z } from "zod";
import { STATES, COLOURS } from "./cards.js";

const ttl = z
  .number()
  .min(1)
  .max(86_400)
  .optional()
  .describe("After this many seconds the display goes back to its clock. Leave out to keep the card until something else is shown.");
const colour = z
  .string()
  .optional()
  .describe(`A colour: one of ${Object.keys(COLOURS).join(", ")}, or "#rrggbb".`);

const ABOUT =
  "Porthole is a small round display (240 x 240 pixels, 1.28 inch) on the user's desk. " +
  "It is glanced at, not read: use few words and large shapes.";

export function mcpServer(screen) {
  const server = new McpServer({ name: "porthole", version: "0.1.0" }, { instructions: ABOUT });

  const shown = (card) => {
    try {
      screen.show(card);
    } catch (error) {
      return { isError: true, content: [{ type: "text", text: `Not shown: ${error.message}` }] };
    }
    const count = screen.displays.size;
    const note = count === 0 ? " No display is connected right now; it will appear when one connects." : "";
    return { content: [{ type: "text", text: `Shown.${note}` }] };
  };
  const withPicture = (result) => {
    if (!result.isError) result.content.push({ type: "image", data: screen.frame.png.toString("base64"), mimeType: "image/png" });
    return result;
  };

  server.registerTool(
    "show_status",
    {
      title: "Show a status",
      description:
        `${ABOUT} This card has a coloured ring and symbol for the state, a short title and an optional line of detail. ` +
        "Use it to say what you or some job are doing. While the state is working, its three dots move by themselves.",
      inputSchema: {
        state: z.enum(Object.keys(STATES)).describe("working (blue), waiting for the user (amber), done (green), error (red) or idle (grey)"),
        title: z.string().max(40).describe("One to three words, e.g. \"Running tests\""),
        detail: z.string().max(80).optional().describe("One short line of detail"),
        ttl_seconds: ttl,
      },
    },
    async (input) => shown({ kind: "status", ...input }),
  );

  server.registerTool(
    "show_value",
    {
      title: "Show a number",
      description: `${ABOUT} This card shows one big value with a label above and a unit below, e.g. 12 / "open PRs", or "21°" / "Munich".`,
      inputSchema: {
        value: z.union([z.string().max(12), z.number()]).describe("The value; eight characters or fewer stay large"),
        label: z.string().max(40).optional(),
        unit: z.string().max(20).optional(),
        color: colour,
        ttl_seconds: ttl,
      },
    },
    async (input) => shown({ kind: "value", ...input }),
  );

  server.registerTool(
    "show_progress",
    {
      title: "Show progress",
      description: `${ABOUT} This card shows a ring that fills up, with the percentage in the middle and an optional label. Call it again as the work advances.`,
      inputSchema: {
        percent: z.number().min(0).max(100),
        label: z.string().max(40).optional(),
        color: colour,
        ttl_seconds: ttl,
      },
    },
    async (input) => shown({ kind: "progress", ...input }),
  );

  server.registerTool(
    "show_text",
    {
      title: "Show a few words",
      description: `${ABOUT} This card shows a short text, centred and as large as fits. A dozen words is the limit of what is readable.`,
      inputSchema: { text: z.string().min(1).max(160), color: colour, ttl_seconds: ttl },
    },
    async (input) => shown({ kind: "text", ...input }),
  );

  server.registerTool(
    "show_svg",
    {
      title: "Show any picture",
      description:
        `${ABOUT} This shows an SVG you write, for anything the other cards cannot do: charts, gauges, icons, diagrams. ` +
        'Use viewBox="0 0 240 240". Only the circle inscribed in that square is visible, so keep everything that matters within ' +
        "about 100 units of the centre (120, 120) and fill the background yourself (dark backgrounds look best). " +
        "Text below 14 units is unreadable. Fonts: Inter and DejaVu Sans; no emoji, no scripts, no animation, no external files. " +
        "The result comes back as a picture so you can check it.",
      inputSchema: { svg: z.string().min(1).describe("A complete <svg> document"), ttl_seconds: ttl },
    },
    async (input) => withPicture(shown({ kind: "svg", ...input })),
  );

  server.registerTool(
    "show_timer",
    {
      title: "Start a countdown",
      description:
        `${ABOUT} This starts a countdown that runs by itself: a ring running down with the time left in the middle. ` +
        "At zero it blinks \"Time's up\" for a minute, then the clock comes back. Call it once; do not call it again to update it.",
      inputSchema: {
        seconds: z.number().min(1).max(86_400).describe("How long, in seconds (25 minutes = 1500)"),
        label: z.string().max(40).optional().describe("What it is for, e.g. \"Focus\" or \"Tea\""),
        color: colour,
      },
    },
    async (input) => shown({ kind: "timer", ...input }),
  );

  server.registerTool(
    "show_animation",
    {
      title: "Show a moving picture",
      description:
        `${ABOUT} This plays SVG frames you write, one after the other, by itself. Each frame follows the rules of show_svg ` +
        '(viewBox="0 0 240 240", keep within the circle, fill the background). ' +
        "The display is slow: it repaints only what differs between frames, so keep the background identical in every frame and move " +
        "small things (a blinking eye, a bouncing ball, a turning hand). For smooth movement use 20 to 30 frames per second " +
        "and many frames with small steps between them; for a blink or a flip, 2 to 4 per second is enough. " +
        "Frames that change the whole screen will stutter. The first frame comes back as a picture so you can check it.",
      inputSchema: {
        frames: z.array(z.string().min(1)).min(2).max(120).describe("Complete <svg> documents, in order"),
        fps: z.number().min(0.2).max(30).optional().describe("Frames per second, up to 30 (default 4)"),
        loop: z.boolean().optional().describe("Start again after the last frame (default true); false stops on the last frame"),
        ttl_seconds: ttl,
      },
    },
    async (input) => withPicture(shown({ kind: "animation", ...input })),
  );

  server.registerTool(
    "clear",
    {
      title: "Back to the clock",
      description: "Takes whatever is on the porthole display away; it then shows its clock.",
      inputSchema: {},
    },
    async () => {
      screen.clear();
      return { content: [{ type: "text", text: "Cleared; the display shows its clock." }] };
    },
  );

  server.registerTool(
    "get_screen",
    {
      title: "Look at the display",
      description: "Returns what the porthole display shows right now, as a picture, and whether a display is connected.",
      inputSchema: {},
      annotations: { readOnlyHint: true },
    },
    async () => withPicture({ content: [{ type: "text", text: JSON.stringify(screen.describe()) }] }),
  );

  return server;
}
