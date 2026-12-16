# porthole

A small round display on a desk that Claude can draw on.

It is a 1.28" round screen and an ESP32-C3 in the hub of a printed ship's
helm. It joins the Wi-Fi and keeps one connection open to a small server.
The server gives Claude a handful of tools (over MCP) for putting things on
the screen: what it is working on, a number worth watching, a progress ring,
a few words, a countdown, or any picture or short animation it cares to
write as SVG. When nobody has
anything to say, it is a clock, with a ring of dots that come up one a
second like pods becoming ready.

![The cards the display can show](docs/cards.png)

## How it works

```
 Claude (MCP tools) ──┐
 hooks, scripts ──────┼──▶ server ──▶ display (ESP32-C3, on the home Wi-Fi)
 anything with curl ──┘   renders a 240 x 240 picture and sends
                          the parts that changed
```

The display is deliberately dumb. It holds no fonts and no layouts; it paints
the pieces of picture the server sends straight onto the glass. Everything
that decides what the screen looks like lives in the server, so new kinds of
cards need no new firmware.

- `server/` renders cards to pixels, holds the display's WebSocket, and
  offers the MCP endpoint and a plain HTTP API. It is Go with no
  dependencies beyond the Go team's own `golang.org/x/image`: the SVG
  renderer, the WebSocket and the MCP endpoint are written out in the
  repository. The container holds one static program and nothing else.
- `firmware/` is Rust without an operating system: Wi-Fi with a setup
  hotspot, an encrypted WebSocket, and a painter.
- `cad/` is the helm as a Python script, with the printable files.
- The server can also offer a small page for people, behind a code: send a
  letter to the display, choose one of several clock faces, set a
  countdown. That makes a display a present for someone who has no Claude.
- `claude/` is how to connect Claude: the MCP command, lines for your
  `CLAUDE.md` that make Claude use the display unasked, and a hook script
  that shows what a Claude Code session is doing.

## Parts

| Part | Notes |
|---|---|
| ESP32-C3 SuperMini | powered and flashed over USB-C |
| GC9A01 round display, 1.28", 240 x 240 | a module with its own regulator, on 5 V |
| Printed helm | stand, wheel (it spins), bezel, back cover |

Seven wires, all on one side of the board:

| Display | ESP32-C3 |
|---|---|
| VCC | 5V |
| GND | G |
| SCL | GPIO 4 |
| SDA | GPIO 3 |
| DC | GPIO 2 |
| CS | GPIO 1 |
| RST | GPIO 0 |

![The helm](docs/helm.png)

## Building one

1. **Run the server** somewhere the display and Claude can both reach, behind
   HTTPS. The certificate must be an ECDSA one (TLS 1.3); the display
   cannot do RSA. `deploy/porthole.yaml` is an example for Kubernetes; the image is
   `ghcr.io/florianwenzel/porthole`. It needs two secrets, `PORTHOLE_TOKEN`
   (for Claude and scripts) and `PORTHOLE_DEVICE_KEY` (for the display).
2. **Flash the display.** Put the server's host name in
   `firmware/server.host` and the device key in `firmware/device.key`, then
   `cargo run --release --bin helm` in `firmware/`.
3. **Give it Wi-Fi.** It opens a hotspot called `Porthole` and shows a QR
   code for it; the page that opens asks for your Wi-Fi.
4. **Connect Claude**: see [claude/README.md](claude/README.md).
5. **Print the helm** from `cad/out/`, or change `cad/helm.py` first.

[AGENTS.md](AGENTS.md) has the details: tools to install, commands, the wire
format, and where to change things.

## Licence

MIT. The helm's seven spokes are a nod to the Kubernetes logo; this project
has no connection to the Kubernetes project.
