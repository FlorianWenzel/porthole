# Working on porthole

A round desk display that shows what its server sends, and a server that
lets Claude (or anything else) decide what that is. This file is for whoever
changes it next, person or coding agent.

## What is where

| Path | What |
|---|---|
| `server/svg.go`, `text.go`, `colors.go` | The SVG renderer: shapes, paths, strokes, gradients, text, embedded pictures |
| `server/cards.go` | The ready-made cards, each a function that returns SVG |
| `server/faces.go` | The clock faces |
| `server/sky.go`, `weather.go` | The enchanted ceiling: a face that shows the sky over a place, and where its weather comes from |
| `server/page.go`, `page.html` | A page for people: letters to the display, clock face, countdown |
| `server/settings.go` | What the page sets, kept in a file |
| `server/wire.go` | The messages that carry pixels to the display |
| `server/screen.go` | What is on the display now; cards that move; the clock; connected displays |
| `server/mcp.go` | Claude's tools, and the MCP protocol itself |
| `server/ws.go` | WebSocket, the server's side |
| `server/main.go` | HTTP, who is let in, a display's connection |
| `firmware/src/bin/main.rs` | The display's program: paints pieces, shows setup and offline notices |
| `firmware/src/net.rs` | Wi-Fi, the setup hotspot and its page, the connection to the server |
| `firmware/src/store.rs`, `web.rs`, `ws.rs`, `hotspot.rs` | Hardware-free parts with tests |
| `firmware/src/bin/display_test.rs` | A test picture for checking the wiring |
| `firmware/web/setup.html` | The Wi-Fi setup page the display serves itself |
| `cad/helm.py` | The printable helm |
| `claude/` | Connecting Claude: MCP command, hook script |
| `deploy/porthole.yaml` | Example Kubernetes manifests |

## The server

Go, with one dependency: `golang.org/x/image` (and what it needs, also from
the Go team) for anti-aliased filling, font outlines and picture scaling.
Keep it that way; that there is nothing else to trust is the point.

```sh
cd server
go test ./...
PORTHOLE_TOKEN=... PORTHOLE_DEVICE_KEY=... go run .     # port 8080; both at least 16 characters
```

A push to `main` that touches `server/` runs the tests and publishes
`ghcr.io/florianwenzel/porthole:<commit>` and `:latest`. The image is built
from `scratch`: one static program, with the fonts and time zones inside.

What is on the display is kept in memory only. After a restart the display
shows the clock until something is shown again.

### The renderer

`RenderSVG` in `svg.go` draws a subset of SVG, listed in `svgRules` in
`mcp.go` (which is also what Claude is told). Not there: style sheets and
classes, filters, masks, clip paths, patterns, `<use>`, animation, emoji.
Unknown elements are skipped, never an error. Group opacity is applied to
each child, so overlapping children of a half-transparent group show through
each other. The fonts are the Go fonts, built in.

To look at what it makes of a file, or to remake `docs/cards.png`:

```sh
PORTHOLE_SVG=in.svg PORTHOLE_PNG=out.png go test -run TestRenderFile .
PORTHOLE_SHEET=../docs/cards.png go test -run TestCardSheet .
```

### Adding a card

1. A function in `cards.go` that returns SVG for a 240 x 240 square (only the
   inscribed circle is visible), a case in `svgFor`, and its fields in `Card`.
2. A tool for it in `mcp.go`. The description is all Claude knows about the
   card, so say what it is for.
3. A line in `TestCards`.

### Cards that move

A countdown, an animation and the dots of a "working" status change by
themselves. The display knows nothing of it: `Screen.motionFor` in
`screen.go` gives such a card a `draw(now)` and an interval, and `Tick`
sends the next picture when it differs.

The server never sends a display more than it can paint. The last message
of a picture is marked, the display answers `ok` when it has painted it, and
only then does the next picture leave; whatever came up in between is
skipped, except the newest (`bring`). `GET /api/screen` says how many
pictures were sent and skipped. Movement is cheap when little changes
between pictures and slow when the whole screen does.

An animation with a fixed set of pictures (`show_animation`, the working
dots) is better still: if its changes fit in the display's memory (96 kB;
the display says how much it has when it connects), the server sends them
once as a "programme" (`newProgramme` in `wire.go`) and the display plays
it by itself, as fast as it can paint and whatever the network does. The
server then sends that display nothing until something else is shown. One
that does not fit is streamed picture by picture as above.

The clock is such a programme too: one dot round the rim lights up every
second. Each minute the server draws the minute's sixty pictures (`clock`
in `screen.go`; two renders, pieced together) and a display plays the rest
of the minute by itself, so an idle display causes one small upload a
minute and nothing else. The faces are in `faces.go`. Whatever a face lights up second by second
must stay within 5 pixels of `podAt`'s sixty points, because that is how a
minute is pieced together; a test checks it.

### Badges

A face in one strong colour can carry a picture of your own in place of its
scarf: a crest, a monogram. Pictures are not part of this repository or of
the image; hand one to the running server and it keeps it with its settings:

```sh
curl -X PUT https://porthole.example.com/api/badge/scarlet \
  -H "Authorization: Bearer <token>" --data-binary @crest.png
```

PNG (transparency is kept) or JPEG; `DELETE` takes it away again.
`PORTHOLE_FACES` limits which faces the page offers.

### The enchanted ceiling

The face called `sky` shows the sky over the place set on the page as it is
now: stars and the moon in its phase, the sun, clouds, rain, snow, a few
floating candles, the time and the temperature. `weather.go` asks
open-meteo.com every ten minutes (free, no account; the only thing the
server ever fetches). Unlike the other faces it is a loop of twelve
pictures that the display plays by itself, drawn anew each minute; it
counts no seconds. Keep what moves small and far apart: a loop must stay
well under the display's 96 kB, and a test checks every kind of weather.

### The page for people

With `PORTHOLE_PAGE_CODE` set, `/` is a small page for a display whose
owner has no Claude.

- **Anyone** who has the address can write a letter. Letters queue up in a
  box (`inbox.go`), the oldest shows on the display, and each stays until it
  is marked read. The box holds 30; one sender may send 5 an hour and
  everyone together 60, and a field no person fills in keeps out the
  simplest machines.
- **Whoever has the code** reads the letters away, chooses the clock face
  and the colour of its seconds, and sets a countdown. Eight wrong codes
  close the door for a quarter of an hour.

With `PORTHOLE_URL` set to the page's own address, a display whose owner
has never been on the page with the code shows a QR code (`qr.go`) that
leads there and lets them in; the first use of the code ends that for good.
`POST /api/welcome` with the bearer token makes it as new again.

The page's requests are under `/page/`; the bearer token's doors (`/mcp`,
`/api`) stay shut to its cookie. `PORTHOLE_LANG=de` makes the page and the
dates German, `PORTHOLE_TITLE` names it, `PORTHOLE_FACES` says which faces
it offers, and `PORTHOLE_DATA` is the folder its settings and letters are
kept in (without it they last until a restart).

### The wire format

Described at the top of `wire.go`; `firmware/src/bin/main.rs` (`Pixels`,
`unpack`) is the other end. Binary WebSocket messages of at most 1000 bytes,
each a rectangle of pixels, either one by one or as runs of one colour. The
server remembers what each display shows and sends only what differs.

Text messages: the display says `hello 3 96000` (its version and its room
for a programme) once after connecting, which makes the server send the
whole picture; `ok` after painting a picture; and `ping`
after 25 quiet seconds, answered with `pong`. (A display that says `hello 1`
is one that does not say `ok`; it is sent pictures as fast as they leave.
One that says `hello 2` plays no programmes.)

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
