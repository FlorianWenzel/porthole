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
        "Use it to say what you or some job are doing.",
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
