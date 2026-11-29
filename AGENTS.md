# Working on porthole

A round desk display that shows what its server sends, and a server that
lets Claude (or anything else) decide what that is. This file is for whoever
changes it next, person or coding agent.

## What is where

| Path | What |
|---|---|
| `server/src/cards.js` | The ready-made cards, each a function that returns SVG |
| `server/src/render.js` | SVG to 240 x 240 pixels (RGB565) and to PNG |
| `server/src/wire.js` | The messages that carry pixels to the display |
| `server/src/screen.js` | What is on the display now; the clock; connected displays |
| `server/src/mcp.js` | Claude's tools |
| `server/src/index.js` | HTTP, WebSocket, who is let in |
| `firmware/src/bin/main.rs` | The display's program: paints pieces, shows setup and offline notices |
| `firmware/src/net.rs` | Wi-Fi, the setup hotspot and its page, the connection to the server |
| `firmware/src/store.rs`, `web.rs`, `ws.rs`, `hotspot.rs` | Hardware-free parts with tests |
| `firmware/src/bin/display_test.rs` | A test picture for checking the wiring |
| `firmware/web/setup.html` | The Wi-Fi setup page the display serves itself |
| `cad/helm.py` | The printable helm |
| `claude/` | Connecting Claude: MCP command, hook script |
| `deploy/porthole.yaml` | Example Kubernetes manifests |

## The server

```sh
cd server
npm install
npm test
PORTHOLE_TOKEN=t PORTHOLE_DEVICE_KEY=k npm start     # port 8080
```

Text needs the fonts Inter or DejaVu Sans installed; the container image
brings them, and its build fails if text does not render.

A push to `main` that touches `server/` runs the tests and publishes
`ghcr.io/florianwenzel/porthole:<commit>` and `:latest`.

What is on the display is kept in memory only. After a restart the display
shows the clock until something is shown again.

### Adding a card

1. A function in `cards.js` that returns SVG for a 240 x 240 square (only the
   inscribed circle is visible), added to `MAKERS` and `KINDS`.
2. A tool for it in `mcp.js`. The description is all Claude knows about the
   card, so say what it is for.
3. A line in the "every card renders" test.

### Cards that move

A countdown, an animation and the dots of a "working" status change by
themselves. The display knows nothing of it: `Screen.motionFor` in
`screen.js` gives such a card a `draw(now)` and an interval, and `tick`
sends the next picture when it differs. A display that cannot keep up skips
pictures rather than falling behind (`bring`); `GET /api/screen` says how
many were sent and skipped. Movement is cheap when little changes between
pictures and slow when the whole screen does.

### The wire format

Described at the top of `wire.js`; `firmware/src/bin/main.rs` (`Pixels`,
`unpack`) is the other end. Binary WebSocket messages of at most 1000 bytes,
each a rectangle of pixels, either one by one or as runs of one colour. The
server remembers what each display shows and sends only what differs.

Text messages: the display says `hello 1` once after connecting, which makes
the server send the whole picture, and `ping` every 25 seconds, answered
with `pong`.

## The firmware

The board is an ESP32-C3 SuperMini; the wiring is in the README and at the
top of `firmware/src/bin/main.rs`.

Before the first build, two files in `firmware/`, neither in the repository:

- `server.host`: the server's host name, e.g. `porthole.example.com`. The
  display connects to it on port 443.
- `device.key`: any long random text, no line break. It must equal the
  server's `PORTHOLE_DEVICE_KEY`.

With the display plugged in by USB:

```sh
cd firmware
cargo run --release --bin helm          # builds, flashes, then shows the log
cargo run --release --bin display_test  # test picture only, no Wi-Fi
tools/host_tests.sh                     # tests of the hardware-free parts
```

`cargo test` does not work: the project only builds for the chip.

To try the display against a server on your own computer, without
encryption: `PORTHOLE_DEV_SERVER=192.168.1.20:8080 cargo run --release --bin helm`.

Things worth knowing:

- **Opening the monitor restarts the display.** So does flashing.
- **Starting takes 20 to 40 seconds** until it has joined the Wi-Fi and
  reached the server.
- **The port name changes** with the USB socket; `ls /dev/cu.usbmodem*`.
- **The server needs an ECDSA certificate.** The chip's TLS library
  (`embedded-tls`) speaks TLS 1.3 only and accepts no RSA signatures; with
  the usual RSA certificate the log says "encryption handshake failed". With
  cert-manager: `privateKey: {algorithm: ECDSA, size: 256}`.
- **The server's certificate is not checked.** The chip has no clock and no
  list of authorities. The connection is encrypted, and the device key keeps
  strangers off the server, but someone who can redirect the display's
  traffic could put a picture on it.
- **Forget the Wi-Fi:**
  `espflash erase-region --chip esp32c3 --port <port> 0x9000 0x6000`. The
  display then opens its hotspot `Porthole` (password `ahoyahoy`) and serves
  the setup page at `http://192.168.4.1`.

## Printing the helm

`cad/helm.py` writes the STL files and preview pictures to `cad/out/` (set up
`cad/.venv` with `manifold3d trimesh numpy matplotlib`). `cad/print/slice.sh`
slices a part for an Elegoo Mars 3 Pro resin printer with PrusaSlicer and
UVtools; the settings that work there are 0.05 mm layers, 4 s per layer and
35 s for the first layers.
