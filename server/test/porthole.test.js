import { test } from "node:test";
import assert from "node:assert/strict";
import WebSocket from "ws";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { wrap, svgFor, colourOf, SIZE } from "../src/cards.js";
import { render } from "../src/render.js";
import { update, paint, MAX_MESSAGE } from "../src/wire.js";
import { Screen } from "../src/screen.js";
import { start } from "../src/index.js";

const quiet = () => {};

test("text is broken into lines that fit", () => {
  assert.deepEqual(wrap("running the tests now", 12, 3), ["running the", "tests now"]);
  assert.deepEqual(wrap("one two three four", 7, 2), ["one two", "three…"]);
  assert.deepEqual(wrap("", 10, 2), []);
  for (const line of wrap("Pneumonoultramicroscopic silicovolcanoconiosis", 10, 9)) assert.ok(line.length <= 10, line);
});

test("colours are names or hex, never anything else", () => {
  assert.equal(colourOf("green", "x"), "#22c55e");
  assert.equal(colourOf("#A1b2C3", "x"), "#A1b2C3");
  assert.equal(colourOf('red" onload="x', "fallback"), "fallback");
});

test("cards escape what they are given", () => {
  const svg = svgFor({ kind: "status", state: "done", title: "<b>&", detail: '"' });
  assert.ok(!svg.includes("<b>"));
  assert.throws(() => svgFor({ kind: "nonsense" }), /unknown kind/);
  assert.throws(() => svgFor({ kind: "svg", svg: "hello" }), /SVG document/);
});

test("every card renders to a full picture", () => {
  const cards = [
    { kind: "status", state: "working", title: "Running tests", detail: "42 of 310 done" },
    { kind: "value", value: 12, label: "open PRs", unit: "today" },
    { kind: "progress", percent: 40, label: "deploying" },
    { kind: "text", text: "Lunch at twelve with the whole team" },
    { kind: "clock", now: 0, timezone: "Europe/Berlin" },
    { kind: "svg", svg: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 480 240"><rect width="480" height="240" fill="red"/></svg>' },
  ];
  for (const card of cards) {
    const { pixels, png } = render(svgFor(card));
    assert.equal(pixels.length, SIZE * SIZE);
    assert.equal(pixels[0], 0, "the corners are outside the round window");
    assert.ok(pixels.some((pixel) => pixel !== 0), card.kind);
    assert.equal(png.subarray(1, 4).toString(), "PNG");
  }
});

test("text is actually drawn (the fonts are found)", () => {
  const lit = (card) => render(svgFor(card)).pixels.filter((pixel) => pixel === 0xffff || pixel > 0xe000).length;
  assert.ok(lit({ kind: "text", text: "HELLO", color: "white" }) > 500);
});

test("updates repaint exactly what changed, in messages the display can hold", () => {
  const first = render(svgFor({ kind: "progress", percent: 10, label: "one" })).pixels;
  const second = render(svgFor({ kind: "progress", percent: 55, label: "two" })).pixels;
  const glass = new Uint16Array(SIZE * SIZE).fill(0x1234);
  const whole = update(null, first);
  for (const message of whole) {
    assert.ok(message.length <= MAX_MESSAGE);
    paint(glass, message);
  }
  assert.deepEqual(glass, first);
  const change = update(first, second);
  for (const message of change) paint(glass, message);
  assert.deepEqual(glass, second);
  assert.deepEqual(update(second, second), []);
  const bytes = (messages) => messages.reduce((sum, message) => sum + message.length, 0);
  assert.ok(bytes(whole) < SIZE * SIZE * 2 / 2, "a flat card is far smaller than its raw pixels");

  // Noise does not compress; it must still arrive intact.
  const noise = Uint16Array.from({ length: SIZE * SIZE }, (_, i) => (i * 7919) & 0xffff);
  const noisy = update(first, noise);
  for (const message of noisy) {
    assert.ok(message.length <= MAX_MESSAGE);
    paint(glass, message);
  }
  assert.deepEqual(glass, noise);
});

test("cards that move draw their next picture when it is due", () => {
  let now = 1_000_000;
  const screen = new Screen({ now: () => now });
  const pictures = [];
  screen.connect((message, done) => {
    pictures.push(message.length);
    done();
  });
  const changes = () => {
    const before = screen.frame;
    screen.tick();
    return screen.frame !== before;
  };

  // A countdown changes once a second, however often it is asked.
  screen.show({ kind: "timer", seconds: 3, label: "Tea" });
  now += 250;
  assert.equal(changes(), false);
  now += 800;
  assert.equal(changes(), true);
  // At zero it says so, blinking, and a minute later the clock is back.
  now += 2000;
  assert.equal(changes(), true);
  const up = screen.frame;
  now += 500;
  assert.equal(changes(), true);
  assert.notEqual(screen.frame, up);
  assert.equal(screen.describe().showing, "timer");
  now += 61_000;
  screen.tick();
  assert.equal(screen.describe().showing, "clock");

  // Frames in a loop, and frames that stop at the last one.
  const frame = (x) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 240"><circle cx="${x}" cy="120" r="20" fill="red"/></svg>`;
  screen.show({ kind: "animation", frames: [frame(80), frame(120), frame(160)], fps: 2 });
  const first = screen.frame;
  now += 500;
  assert.equal(changes(), true);
  now += 1000;
  screen.tick();
  assert.equal(screen.frame, first, "the loop comes round");
  screen.show({ kind: "animation", frames: [frame(80), frame(160)], fps: 2, loop: false });
  now += 5000;
  screen.tick();
  const last = screen.frame;
  now += 5000;
  assert.equal(changes(), false);
  assert.equal(screen.frame, last);
  assert.equal(screen.describe().card.frames, 2);

  // A working status moves its dots; a finished one stands still.
  screen.show({ kind: "status", state: "working", title: "Building" });
  now += 500;
  assert.equal(changes(), true);
  screen.show({ kind: "status", state: "done", title: "Built" });
  now += 500;
  assert.equal(changes(), false);

  // A bad card changes nothing.
  assert.throws(() => screen.show({ kind: "animation", frames: [frame(1), "nope"] }), /frame 2/);
  assert.throws(() => screen.show({ kind: "timer", seconds: 0 }), /seconds/);
  assert.equal(screen.describe().card.title, "Built");
  assert.ok(pictures.length > 8);
  screen.stop();
});

test("a display, the API and Claude's tools work together", async () => {
  const server = await start({ token: "secret", deviceKey: "key", port: 0, log: quiet });
  const base = `http://127.0.0.1:${server.port}`;
  try {
    // Wrong key: turned away.
    await new Promise((resolve) => new WebSocket(`${base.replace("http", "ws")}/device?key=nope`).on("error", resolve));

    const glass = new Uint16Array(SIZE * SIZE);
    const display = new WebSocket(`${base.replace("http", "ws")}/device?key=key`);
    display.on("message", (data, binary) => binary && paint(glass, data));
    await new Promise((resolve) => display.on("open", resolve));
    display.send("hello 1");
    const settled = async () => {
      for (let i = 0; i < 100; i++) {
        await new Promise((resolve) => setTimeout(resolve, 10));
        if (Buffer.from(glass.buffer).equals(Buffer.from(server.screen.frame.pixels.buffer))) return;
      }
      assert.fail("the display never showed what the server holds");
    };
    await settled(); // the clock

    assert.equal((await fetch(`${base}/api/screen`)).status, 401);
    const headers = { authorization: "Bearer secret", "content-type": "application/json" };
    let answer = await fetch(`${base}/api/show`, { method: "POST", headers, body: JSON.stringify({ kind: "value", value: 7 }) });
    assert.equal(answer.status, 200);
    assert.equal((await answer.json()).displays_connected, 1);
    await settled();
    answer = await fetch(`${base}/api/show`, { method: "POST", headers, body: JSON.stringify({ kind: "what" }) });
    assert.equal(answer.status, 400);

    const client = new Client({ name: "test", version: "1" });
    await client.connect(
      new StreamableHTTPClientTransport(new URL(`${base}/mcp`), { requestInit: { headers: { authorization: "Bearer secret" } } }),
    );
    const { tools } = await client.listTools();
    assert.deepEqual(
      tools.map((tool) => tool.name).sort(),
      ["clear", "get_screen", "show_animation", "show_progress", "show_status", "show_svg", "show_text", "show_timer", "show_value"],
    );
    let result = await client.callTool({ name: "show_status", arguments: { state: "waiting", title: "Your turn" } });
    assert.match(result.content[0].text, /^Shown\.$/);
    await settled();
    assert.equal(server.screen.describe().card.title, "Your turn");
    result = await client.callTool({ name: "show_svg", arguments: { svg: "<p>no</p>" } });
    assert.equal(result.isError, true);
    result = await client.callTool({ name: "get_screen", arguments: {} });
    assert.equal(result.content[1].type, "image");
    await client.callTool({ name: "clear", arguments: {} });
    await settled();
    assert.equal(server.screen.describe().showing, "clock");
    await client.close();
    display.close();
  } finally {
    await server.close();
  }
});
