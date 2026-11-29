package main

// The tools Claude gets for the display: an MCP server over HTTP, written
// out by hand. It keeps no sessions; every request stands for itself.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
)

const about = "Porthole is a small round display (240 x 240 pixels, 1.28 inch) on the user's desk. " +
	"It is glanced at, not read: use few words and large shapes."

const svgRules = `Use viewBox="0 0 240 240". Only the circle inscribed in that square is visible, so keep everything that matters within ` +
	"about 100 units of the centre (120, 120) and fill the background yourself (dark backgrounds look best). " +
	"Text below 14 units is unreadable. The renderer is a small one: it knows rect, circle, ellipse, line, polyline, polygon, path, " +
	"text and tspan, g, linear and radial gradients, transforms, opacity, dashes, and <image> with a data: address. " +
	"Write styling as attributes or style=\"...\"; there are no style sheets or classes, no filters, masks, clip paths, " +
	"patterns, <use>, animation or emoji. Fonts: one sans-serif (regular, bold, italic) and one monospace."

// The MCP versions this server can speak, newest first.
var mcpVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
	kind        string         // of the card it shows; "" for the others
	picture     bool           // send the result back as a picture
}

type props = map[string]any

func schema(required []string, properties props) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

var (
	ttlProp = props{"type": "number", "minimum": 1, "maximum": 86400,
		"description": "After this many seconds the display goes back to its clock. Leave out to keep the card until something else is shown."}
	colourProp = props{"type": "string", "description": "A colour: one of " + strings.Join(colourNames, ", ") + `, or "#rrggbb".`}
	text       = func(max int, description string) props {
		return props{"type": "string", "maxLength": max, "description": description}
	}
)

var tools = []tool{
	{
		Name: "show_status", Title: "Show a status", kind: "status",
		Description: about + " This card has a coloured ring and symbol for the state, a short title and an optional line of detail. " +
			"Use it to say what you or some job are doing. While the state is working, its three dots move by themselves.",
		InputSchema: schema([]string{"state", "title"}, props{
			"state":       props{"type": "string", "enum": stateNames, "description": "working (blue), waiting for the user (amber), done (green), error (red) or idle (grey)"},
			"title":       text(40, `One to three words, e.g. "Running tests"`),
			"detail":      text(80, "One short line of detail"),
			"ttl_seconds": ttlProp,
		}),
	},
	{
		Name: "show_value", Title: "Show a number", kind: "value",
		Description: about + ` This card shows one big value with a label above and a unit below, e.g. 12 / "open PRs", or "21°" / "Munich".`,
		InputSchema: schema([]string{"value"}, props{
			"value":       props{"type": []string{"string", "number"}, "description": "The value; eight characters or fewer stay large"},
			"label":       text(40, "What the value is"),
			"unit":        text(20, "Its unit, or a second line"),
			"color":       colourProp,
			"ttl_seconds": ttlProp,
		}),
	},
	{
		Name: "show_progress", Title: "Show progress", kind: "progress",
		Description: about + " This card shows a ring that fills up, with the percentage in the middle and an optional label. Call it again as the work advances.",
		InputSchema: schema([]string{"percent"}, props{
			"percent":     props{"type": "number", "minimum": 0, "maximum": 100},
			"label":       text(40, "What is progressing"),
			"color":       colourProp,
			"ttl_seconds": ttlProp,
		}),
	},
	{
		Name: "show_text", Title: "Show a few words", kind: "text",
		Description: about + " This card shows a short text, centred and as large as fits. A dozen words is the limit of what is readable.",
		InputSchema: schema([]string{"text"}, props{"text": text(160, "The words"), "color": colourProp, "ttl_seconds": ttlProp}),
	},
	{
		Name: "show_svg", Title: "Show any picture", kind: "svg", picture: true,
		Description: about + " This shows an SVG you write, for anything the other cards cannot do: charts, gauges, icons, diagrams. " +
			svgRules + " The result comes back as a picture so you can check it.",
		InputSchema: schema([]string{"svg"}, props{"svg": props{"type": "string", "description": "A complete <svg> document"}, "ttl_seconds": ttlProp}),
	},
	{
		Name: "show_timer", Title: "Start a countdown", kind: "timer",
		Description: about + " This starts a countdown that runs by itself: a ring running down with the time left in the middle. " +
			`At zero it blinks "Time's up" for a minute, then the clock comes back. Call it once; do not call it again to update it.`,
		InputSchema: schema([]string{"seconds"}, props{
			"seconds": props{"type": "number", "minimum": 1, "maximum": 86400, "description": "How long, in seconds (25 minutes = 1500)"},
			"label":   text(40, `What it is for, e.g. "Focus" or "Tea"`),
			"color":   colourProp,
		}),
	},
	{
		Name: "show_animation", Title: "Show a moving picture", kind: "animation", picture: true,
		Description: about + " This plays SVG frames you write, one after the other, by itself. Each frame follows the rules of show_svg. " +
			"The display repaints only what differs between frames, so keep the background identical in every frame and move " +
			"small things (a blinking eye, a bouncing ball, a turning hand). Such an animation is handed to the display whole and " +
			"plays perfectly smoothly; one that changes large areas in every frame does not fit in its memory, is sent frame " +
			"by frame instead and stutters. For smooth movement use 20 to 30 frames per second and many frames with small " +
			"steps between them; for a blink or a flip, 2 to 4 per second is enough. " +
			"The first frame comes back as a picture so you can check it.",
		InputSchema: schema([]string{"frames"}, props{
			"frames":      props{"type": "array", "minItems": 2, "maxItems": maxFrames, "items": props{"type": "string"}, "description": "Complete <svg> documents, in order"},
			"fps":         props{"type": "number", "minimum": 0.2, "maximum": 30, "description": "Frames per second, up to 30 (default 4)"},
			"loop":        props{"type": "boolean", "description": "Start again after the last frame (default true); false stops on the last frame"},
			"ttl_seconds": ttlProp,
		}),
	},
	{
		Name: "clear", Title: "Back to the clock",
		Description: "Takes whatever is on the porthole display away; it then shows its clock.",
		InputSchema: schema(nil, props{}),
	},
	{
		Name: "get_screen", Title: "Look at the display", picture: true,
		Description: "Returns what the porthole display shows right now, as a picture, and whether a display is connected.",
		InputSchema: schema(nil, props{}),
		Annotations: map[string]any{"readOnlyHint": true},
	},
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type toolResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

// serveMCP answers one POST to /mcp.
func serveMCP(screen *Screen, w http.ResponseWriter, body []byte) {
	trimmed := strings.TrimSpace(string(body))
	var requests []rpcRequest
	batch := strings.HasPrefix(trimmed, "[")
	var err error
	if batch {
		err = json.Unmarshal(body, &requests)
	} else {
		var one rpcRequest
		err = json.Unmarshal(body, &one)
		requests = []rpcRequest{one}
	}
	if err != nil || len(requests) == 0 {
		writeJSON(w, http.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "Parse error"}})
		return
	}
	var responses []rpcResponse
	for _, request := range requests {
		// What carries no id wants no answer.
		if len(request.ID) == 0 || string(request.ID) == "null" {
			continue
		}
		response := rpcResponse{JSONRPC: "2.0", ID: request.ID}
		if request.JSONRPC != "2.0" || request.Method == "" {
			response.Error = &rpcError{-32600, "Invalid request"}
		} else {
			response.Result, response.Error = handleMCP(screen, request)
		}
		responses = append(responses, response)
	}
	switch {
	case len(responses) == 0:
		w.WriteHeader(http.StatusAccepted)
	case batch:
		writeJSON(w, http.StatusOK, responses)
	default:
		writeJSON(w, http.StatusOK, responses[0])
	}
}

func handleMCP(screen *Screen, request rpcRequest) (any, *rpcError) {
	switch request.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(request.Params, &params)
		version := mcpVersions[0]
		for _, known := range mcpVersions {
			if known == params.ProtocolVersion {
				version = known
			}
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "porthole", "title": "Porthole", "version": version0},
			"instructions":    about,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, &rpcError{-32602, "Invalid params"}
		}
		for _, t := range tools {
			if t.Name == params.Name {
				return callTool(screen, t, params.Arguments), nil
			}
		}
		return nil, &rpcError{-32602, "Unknown tool: " + params.Name}
	}
	return nil, &rpcError{-32601, "Method not found: " + request.Method}
}

func callTool(screen *Screen, t tool, arguments json.RawMessage) toolResult {
	result := toolResult{}
	say := func(text string) { result.Content = append(result.Content, content{Type: "text", Text: text}) }
	switch {
	case t.kind != "":
		var card Card
		if len(arguments) > 0 {
			if err := json.Unmarshal(arguments, &card); err != nil {
				return toolResult{Content: []content{{Type: "text", Text: "Not shown: the arguments do not fit the tool (" + err.Error() + ")"}}, IsError: true}
			}
		}
		card.Kind = t.kind
		if err := screen.Show(card); err != nil {
			return toolResult{Content: []content{{Type: "text", Text: "Not shown: " + err.Error()}}, IsError: true}
		}
		if screen.Describe().Connected == 0 {
			say("Shown. No display is connected right now; it will appear when one connects.")
		} else {
			say("Shown.")
		}
	case t.Name == "clear":
		screen.Clear()
		say("Cleared; the display shows its clock.")
	default: // get_screen
		described, _ := json.Marshal(screen.Describe())
		say(string(described))
	}
	if t.picture {
		result.Content = append(result.Content, content{Type: "image", Data: base64.StdEncoding.EncodeToString(screen.Picture()), MimeType: "image/png"})
	}
	return result
}
