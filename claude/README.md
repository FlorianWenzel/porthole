# Connecting Claude

## The tools (MCP)

The server speaks MCP over HTTP at `/mcp`, guarded by the bearer token in
`PORTHOLE_TOKEN`. For Claude Code:

```sh
claude mcp add --transport http --scope user porthole https://porthole.example.com/mcp \
  --header "Authorization: Bearer <your token>"
```

Claude then has these tools:

| Tool | Shows |
|---|---|
| `show_status` | a state (working, waiting, done, error, idle) with a title and a line of detail |
| `show_value` | one big number or short value with a label |
| `show_progress` | a ring that fills up, with the percentage |
| `show_text` | a few words, as large as fits |
| `show_svg` | any picture Claude writes as SVG |
| `show_timer` | a countdown that runs by itself, then blinks "Time's up" |
| `show_animation` | SVG frames Claude writes, played in a loop |
| `clear` | the clock again |
| `get_screen` | nothing new; returns what is on the display as a picture |

Every `show_` tool except the timer takes `ttl_seconds`, after which the
clock comes back. The dots of a "working" status move by themselves.

## Using it without being asked

The tools tell Claude what the display is, not when to use it. For that,
copy the lines in [CLAUDE.md](CLAUDE.md) into your own `~/.claude/CLAUDE.md`
(it applies to every project on that computer):

```sh
cat claude/CLAUDE.md >> ~/.claude/CLAUDE.md
```

Claude reads the file when a session starts. It follows it most of the
time, not every time; for status that never gets forgotten, use the hooks
below.

## What a session is doing (hooks)

`porthole-status.sh` posts a status card. Wired to Claude Code's hooks it
shows by itself when a session is working, waiting for you, or done. In
`~/.claude/settings.json`:

```json
{
  "env": {
    "PORTHOLE_URL": "https://porthole.example.com",
    "PORTHOLE_TOKEN": "<your token>"
  },
  "hooks": {
    "UserPromptSubmit": [{ "hooks": [{ "type": "command", "command": "/path/to/porthole/claude/porthole-status.sh working" }] }],
    "Notification": [{ "hooks": [{ "type": "command", "command": "/path/to/porthole/claude/porthole-status.sh waiting" }] }],
    "Stop": [{ "hooks": [{ "type": "command", "command": "/path/to/porthole/claude/porthole-status.sh done" }] }]
  }
}
```

There is one display and the last card wins, so with several sessions at
once it shows whichever spoke last.

## Without Claude

Anything that can make an HTTP request can show a card:

```sh
curl -X POST https://porthole.example.com/api/show \
  -H "Authorization: Bearer <your token>" -H "Content-Type: application/json" \
  -d '{"kind":"value","value":12,"label":"open PRs","ttl_seconds":300}'
```

The kinds and their fields are the tools' above: `status` (`state`, `title`,
`detail`), `value` (`value`, `label`, `unit`, `color`), `progress`
(`percent`, `label`, `color`), `text` (`text`, `color`), `svg` (`svg`),
`timer` (`seconds`, `label`, `color`) and `animation` (`frames`, `fps`,
`loop`).
`POST /api/clear` brings the clock back, and `GET /api/screen.png` is the
picture on the display.
