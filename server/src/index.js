// Porthole's backend. One process that
//   - holds the WebSocket connections of the displays      GET  /device?key=...
//   - gives Claude its tools over MCP (streamable HTTP)    POST /mcp
//   - takes cards from scripts and hooks                   POST /api/show, /api/clear
//   - shows what is on the display                         GET  /api/screen, /api/screen.png
//
// Settings, all from the environment:
//   PORTHOLE_TOKEN      what callers of /mcp and /api must present as a bearer token
//   PORTHOLE_DEVICE_KEY what a display must present; built into its firmware
//   PORTHOLE_TIMEZONE   for the clock (default Europe/Berlin)
//   PORT                default 8080

import { createServer } from "node:http";
import { timingSafeEqual, createHash } from "node:crypto";
import { WebSocketServer } from "ws";
import { StreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/streamableHttp.js";
import { Screen } from "./screen.js";
import { mcpServer } from "./mcp.js";

const same = (a, b) => {
  const digest = (text) => createHash("sha256").update(String(text)).digest();
  return timingSafeEqual(digest(a), digest(b));
};

async function body(request, limit = 2_500_000) {
  const chunks = [];
  let size = 0;
  for await (const chunk of request) {
    size += chunk.length;
    if (size > limit) throw Object.assign(new Error("too large"), { status: 413 });
    chunks.push(chunk);
  }
  if (size === 0) return undefined;
  try {
    return JSON.parse(Buffer.concat(chunks).toString("utf8"));
  } catch {
    throw Object.assign(new Error("the body is not JSON"), { status: 400 });
  }
}

export function start({ token, deviceKey, timezone, port = 8080, log = console.log } = {}) {
  if (!token || !deviceKey) throw new Error("PORTHOLE_TOKEN and PORTHOLE_DEVICE_KEY must be set");
  const screen = new Screen({ timezone });
  screen.startClock();

  const json = (response, status, value) => {
    response.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
    response.end(JSON.stringify(value));
  };
  const allowed = (request) => {
    const [scheme, given] = (request.headers.authorization ?? "").split(" ");
    return scheme?.toLowerCase() === "bearer" && given !== undefined && same(given, token);
  };

  const server = createServer(async (request, response) => {
    const url = new URL(request.url, "http://porthole");
    const route = `${request.method} ${url.pathname}`;
    try {
      if (route === "GET /healthz") return json(response, 200, { ok: true });
      if (route === "GET /") {
        response.writeHead(200, { "content-type": "text/plain; charset=utf-8" });
        return response.end("porthole: a round display on a desk that Claude can draw on.\nhttps://github.com/FlorianWenzel/porthole\n");
      }
      if (url.pathname !== "/mcp" && !url.pathname.startsWith("/api/")) return json(response, 404, { error: "not found" });
      if (!allowed(request)) {
        response.setHeader("www-authenticate", "Bearer");
        return json(response, 401, { error: "a bearer token is required" });
      }

      if (url.pathname === "/mcp") {
        if (request.method !== "POST") {
          response.setHeader("allow", "POST");
          return json(response, 405, { jsonrpc: "2.0", error: { code: -32000, message: "Method not allowed." }, id: null });
        }
        // No sessions: every request gets a server of its own.
        const tools = mcpServer(screen);
        const transport = new StreamableHTTPServerTransport({ sessionIdGenerator: undefined, enableJsonResponse: true });
        response.on("close", () => {
          transport.close();
          tools.close();
        });
        await tools.connect(transport);
        return await transport.handleRequest(request, response, await body(request));
      }

      if (route === "POST /api/show") {
        const card = await body(request);
        try {
          screen.show(card ?? {});
        } catch (error) {
          return json(response, 400, { error: error.message });
        }
        return json(response, 200, screen.describe());
      }
      if (route === "POST /api/clear") {
        screen.clear();
        return json(response, 200, screen.describe());
      }
      if (route === "GET /api/screen") return json(response, 200, screen.describe());
      if (route === "GET /api/screen.png") {
        response.writeHead(200, { "content-type": "image/png", "cache-control": "no-store" });
        return response.end(screen.frame.png);
      }
      return json(response, 404, { error: "not found" });
    } catch (error) {
      if (!error.status) log("request failed:", error);
      if (!response.headersSent) json(response, error.status ?? 500, { error: error.status ? error.message : "internal error" });
      else response.end();
    }
  });

  const sockets = new WebSocketServer({ noServer: true, maxPayload: 4096 });
  server.on("upgrade", (request, socket, head) => {
    const url = new URL(request.url, "http://porthole");
    const key = url.searchParams.get("key") ?? "";
    if (url.pathname !== "/device" || !same(key, deviceKey)) {
      socket.end("HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n");
      return;
    }
    sockets.handleUpgrade(request, socket, head, (ws) => {
      log("a display connected");
      let heard = Date.now();
      let disconnect = () => {};
      ws.on("message", (data, binary) => {
        heard = Date.now();
        if (binary) return;
        const message = data.toString();
        if (message === "ping") ws.send("pong");
        // The display says hello once it is ready to paint.
        else if (message.startsWith("hello")) {
          disconnect();
          disconnect = screen.connect((bytes, done) => ws.send(bytes, { binary: true }, done));
        } else log("the display says:", message);
      });
      // A display that has gone without a word (pulled plug, lost Wi-Fi).
      const watch = setInterval(() => {
        if (Date.now() - heard > 90_000) ws.terminate();
      }, 30_000);
      ws.on("close", () => {
        clearInterval(watch);
        disconnect();
        log("a display disconnected");
      });
      ws.on("error", () => ws.terminate());
    });
  });

  return new Promise((resolve) => {
    server.listen(port, () => {
      log(`porthole listening on ${server.address().port}`);
      resolve({
        port: server.address().port,
        screen,
        close: () => {
          screen.stop();
          for (const ws of sockets.clients) ws.terminate();
          return new Promise((done) => server.close(done));
        },
      });
    });
  });
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const running = await start({
    token: process.env.PORTHOLE_TOKEN,
    deviceKey: process.env.PORTHOLE_DEVICE_KEY,
    timezone: process.env.PORTHOLE_TIMEZONE || "Europe/Berlin",
    port: Number(process.env.PORT) || 8080,
  });
  for (const signal of ["SIGTERM", "SIGINT"]) process.on(signal, () => running.close().then(() => process.exit(0)));
}
