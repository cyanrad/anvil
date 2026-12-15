package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"steel/internal/computer"
)

const mcpComputerServerName = "steel_computer"

var computerUseMentionRE = regexp.MustCompile(`(?i)(?:^|[\s(\[])#(?:"computer\s+use"|computer(?:[\s_-]+use)?)(?:$|[\s.,!?;:)\]])`)

// PromptRequestsComputerUse accepts #Computer and the original #Computer Use aliases.
func PromptRequestsComputerUse(prompt string) bool {
	return matchesPromptCommand(prompt, computerUseMentionRE)
}

func buildComputerUsePromptPrefix(providerID string) string {
	server := mcpServerName
	if providerID != "claude" && providerID != "cursor" && providerID != "openai" {
		server = mcpComputerServerName
	}
	var b strings.Builder
	b.WriteString("[Steel Computer Use Active]\n")
	b.WriteString("The user explicitly enabled #Computer for this turn. An always-on-top indicator and emergency STOP button (Ctrl+Alt+Esc) are visible on their screen.\n")
	b.WriteString(fmt.Sprintf("Use the native MCP Computer Use tools (server: %s) directly with these exact parameters:\n", server))
	b.WriteString("- computer_screenshot({monitor?: int (0=primary, 1..N=secondary, -1=all), grid?: bool, region?: {left,top,width,height}})\n")
	b.WriteString("- computer_click({x: int, y: int, button?: 'left'|'right'|'middle', clicks?: 1|2|3, modifiers?: string[], capture_after?: bool})\n")
	b.WriteString("- computer_move({x: int, y: int, capture_after?: bool})\n")
	b.WriteString("- computer_drag({start_x: int, start_y: int, end_x: int, end_y: int, button?: string, duration_ms?: int, capture_after?: bool})\n")
	b.WriteString("- computer_scroll({x: int, y: int, direction: 'up'|'down'|'left'|'right', amount?: int, capture_after?: bool})\n")
	b.WriteString("- computer_type({text: string, press_enter?: bool, capture_after?: bool})\n")
	b.WriteString("- computer_key({key: string (e.g. 'enter','tab','escape','ctrl+c','ctrl+l','alt+tab','win+r'), repeat?: int, capture_after?: bool})\n")
	b.WriteString("- computer_windows({action?: 'list'|'focus'|'minimize'|'maximize'|'restore', query?: string, handle?: string, capture_after?: bool}) — 'list' returns every window with its monitor index and monitors list.\n")
	b.WriteString("- computer_wait({ms?: int, capture_after?: bool})\n")
	b.WriteString("Operating rules:\n")
	b.WriteString("1. Be fast and minimize tool round-trips: for window-management tasks (focus/minimize/maximize/restore), call computer_windows directly without taking unnecessary screenshots. When visual inspection is needed, call computer_screenshot first.\n")
	b.WriteString("2. All (x, y) coordinates are in the exact pixel space of the most recent screenshot (0..image_width-1, 0..image_height-1). The blue crosshair ring shows the current cursor position. Use grid:true or region zoom only when a target is tiny or crowded.\n")
	b.WriteString("3. Action tools return a fresh post-action screenshot by default (except computer_windows list/minimize). Set capture_after:false when chaining back-to-back steps (e.g. click then type). If your client offloads inline MCP images, inspect screenshot_path with your file Read tool only when you actually need to see pixels.\n")
	b.WriteString("4. Prefer computer_windows(action:'focus', query:'...') to switch apps cleanly instead of guessing taskbar icons.\n")
	b.WriteString("5. Act deliberately, avoid destructive actions the user did not ask for, and finish promptly once confirmed.\n")
	b.WriteString("[/Steel Computer Use Active]\n\n")
	return b.String()
}

func computerUseMCPTools() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "computer_screenshot",
			Description: "Capture a screenshot of the user's desktop (or a specific monitor / zoomed region). Returns the screenshot image, its saved screenshot_path, image_width/image_height coordinate space, cursor position, active window, and monitor list.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"monitor": map[string]any{
						"type":        "integer",
						"description": "Display index to capture (0 = primary monitor, 1..N = secondary monitors, -1 = full virtual desktop across all monitors). Defaults to 0.",
					},
					"grid": map[string]any{
						"type":        "boolean",
						"description": "If true, draws a subtle 100px labeled pixel coordinate grid over the screenshot for higher click precision.",
					},
					"region": map[string]any{
						"type":        "object",
						"description": "Optional zoomed crop rectangle in the current screenshot's image coordinates {left, top, width, height} for inspecting tiny buttons or text.",
						"required":    []string{"left", "top", "width", "height"},
						"properties": map[string]any{
							"left":   map[string]any{"type": "integer"},
							"top":    map[string]any{"type": "integer"},
							"width":  map[string]any{"type": "integer"},
							"height": map[string]any{"type": "integer"},
						},
					},
				},
			},
		},
		{
			Name:        "computer_click",
			Description: "Move the mouse cursor to (x, y) in the latest screenshot's image pixel coordinates and click. Returns a fresh post-action screenshot by default.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"x", "y"},
				"properties": map[string]any{
					"x":             map[string]any{"type": "integer", "description": "Horizontal pixel coordinate in the latest screenshot (0..image_width-1)."},
					"y":             map[string]any{"type": "integer", "description": "Vertical pixel coordinate in the latest screenshot (0..image_height-1)."},
					"button":        map[string]any{"type": "string", "enum": []string{"left", "right", "middle"}, "description": "Mouse button to click (default: left)."},
					"clicks":        map[string]any{"type": "integer", "description": "Number of clicks: 1 for single click, 2 for double click, 3 for triple click (default: 1)."},
					"modifiers":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional modifier keys to hold while clicking (e.g. ['ctrl'], ['shift'], ['alt'])."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture and return a fresh screenshot after clicking (default: true)."},
				},
			},
		},
		{
			Name:        "computer_move",
			Description: "Move/hover the mouse cursor to (x, y) in the latest screenshot's image pixel coordinates without clicking.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"x", "y"},
				"properties": map[string]any{
					"x":             map[string]any{"type": "integer", "description": "Horizontal pixel coordinate in the latest screenshot."},
					"y":             map[string]any{"type": "integer", "description": "Vertical pixel coordinate in the latest screenshot."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after moving (default: false; set true to inspect hover tooltips/menus)."},
				},
			},
		},
		{
			Name:        "computer_drag",
			Description: "Press and smoothly drag the mouse from (start_x, start_y) to (end_x, end_y) in screenshot image pixel coordinates.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"start_x", "start_y", "end_x", "end_y"},
				"properties": map[string]any{
					"start_x":       map[string]any{"type": "integer"},
					"start_y":       map[string]any{"type": "integer"},
					"end_x":         map[string]any{"type": "integer"},
					"end_y":         map[string]any{"type": "integer"},
					"button":        map[string]any{"type": "string", "enum": []string{"left", "right", "middle"}, "description": "Mouse button to hold during drag (default: left)."},
					"duration_ms":   map[string]any{"type": "integer", "description": "Drag duration in milliseconds (default: 260)."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after dragging (default: true)."},
				},
			},
		},
		{
			Name:        "computer_scroll",
			Description: "Move to (x, y) in screenshot image pixel coordinates and scroll the mouse wheel.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"x", "y", "direction"},
				"properties": map[string]any{
					"x":             map[string]any{"type": "integer"},
					"y":             map[string]any{"type": "integer"},
					"direction":     map[string]any{"type": "string", "enum": []string{"up", "down", "left", "right"}, "description": "Scroll direction."},
					"amount":        map[string]any{"type": "integer", "description": "Wheel notches to scroll (default: 3, max: 40)."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after scrolling (default: true)."},
				},
			},
		},
		{
			Name:        "computer_type",
			Description: "Type Unicode text into the currently focused input or window. Click the target input first if it is not focused.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"text"},
				"properties": map[string]any{
					"text":          map[string]any{"type": "string", "description": "Text to type (supports Unicode, punctuation, newlines, and tabs)."},
					"press_enter":   map[string]any{"type": "boolean", "description": "If true, press Enter immediately after typing."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after typing (default: true)."},
				},
			},
		},
		{
			Name:        "computer_key",
			Description: "Press a single key or hotkey combination such as 'enter', 'tab', 'escape', 'backspace', 'ctrl+c', 'ctrl+v', 'ctrl+l', 'alt+tab', 'win+r', 'ctrl+shift+s', 'f5', 'up', 'down', 'left', 'right'.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"key"},
				"properties": map[string]any{
					"key":           map[string]any{"type": "string", "description": "Key name or '+'-separated hotkey chord."},
					"repeat":        map[string]any{"type": "integer", "description": "Times to repeat the key press (default: 1, max: 50)."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after pressing the key (default: true)."},
				},
			},
		},
		{
			Name:        "computer_windows",
			Description: "List visible top-level desktop windows or focus/minimize/maximize/restore a window by title/process substring or handle.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":        map[string]any{"type": "string", "enum": []string{"list", "focus", "minimize", "maximize", "restore"}, "description": "Action to perform (default: list)."},
					"query":         map[string]any{"type": "string", "description": "Case-insensitive window title or process name substring (for focus/minimize/maximize/restore)."},
					"handle":        map[string]any{"type": "string", "description": "Optional exact window handle (e.g. '0x1a0b2c') returned by action:'list'."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after changing window state (default: true for non-list actions)."},
				},
			},
		},
		{
			Name:        "computer_wait",
			Description: "Wait for UI animations, page loads, or app startup to settle, then return a fresh screenshot.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ms":            map[string]any{"type": "integer", "description": "Milliseconds to wait (default: 1000, min: 50, max: 10000)."},
					"capture_after": map[string]any{"type": "boolean", "description": "Capture a fresh screenshot after waiting (default: true)."},
				},
			},
		},
	}
}

func isComputerUseToolName(name string) bool {
	return strings.HasPrefix(strings.TrimSpace(name), "computer_")
}

func mcpScreenshotResult(meta map[string]any, shot *computer.CaptureResult) mcpToolResult {
	if meta == nil {
		meta = map[string]any{}
	}
	if shot != nil {
		meta["screenshot_path"] = shot.ImagePath
		meta["image_width"] = shot.ImageWidth
		meta["image_height"] = shot.ImageHeight
		meta["screen_width"] = shot.ScreenWidth
		meta["screen_height"] = shot.ScreenHeight
		meta["origin_x"] = shot.OriginX
		meta["origin_y"] = shot.OriginY
		meta["monitor"] = shot.Monitor
		meta["cursor"] = shot.Cursor
		if shot.ActiveWindow != nil {
			meta["active_window"] = shot.ActiveWindow
		}
		if len(shot.Monitors) > 0 {
			meta["monitors"] = shot.Monitors
		}
		meta["note"] = fmt.Sprintf(
			"Click/move/drag/scroll coordinates use image pixels (0..%d x 0..%d). If your client does not show inline MCP images, inspect screenshot_path with your Read tool.",
			max(shot.ImageWidth-1, 0),
			max(shot.ImageHeight-1, 0),
		)
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	content := []mcpContentItem{{Type: "text", Text: string(b)}}
	if shot != nil && shot.ImageBase64 != "" {
		content = append(content, mcpContentItem{
			Type:     "image",
			Data:     shot.ImageBase64,
			MimeType: shot.MimeType,
		})
	}
	return mcpToolResult{Content: content}
}

func boolOrDefault(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}

func (r *Runner) resolveComputerRunID(callCtx mcpCallContext) (string, error) {
	if r.computer == nil {
		return "", fmt.Errorf("computer use manager is not initialized")
	}
	if callCtx.runID != "" && r.computer.IsRunActive(callCtx.runID) {
		return callCtx.runID, nil
	}
	// Gemini shares a single mcp_config.json server entry across concurrent computer-use runs;
	// fall back to the active computer-use run when invoked through the computer-use endpoint.
	if callCtx.computerUse {
		if snap := r.computer.Status(); snap.Active && snap.RunID != "" {
			return snap.RunID, nil
		}
	}
	return "", fmt.Errorf("computer use is only enabled when the user explicitly includes #Computer in their prompt")
}

func (r *Runner) executeComputerTool(ctx context.Context, name string, rawArgs json.RawMessage, callCtx mcpCallContext) mcpToolResult {
	runID, err := r.resolveComputerRunID(callCtx)
	if err != nil {
		return mcpErrorResult(err.Error())
	}

	switch name {
	case "computer_screenshot":
		var args struct {
			Monitor *int           `json:"monitor"`
			Grid    bool           `json:"grid"`
			Region  *computer.Rect `json:"region"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		mon := 0
		if args.Monitor != nil {
			mon = *args.Monitor
		}
		shot, err := r.computer.Screenshot(ctx, runID, computer.CaptureOptions{
			Monitor: mon,
			Grid:    args.Grid,
			Region:  args.Region,
		})
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{"ok": true, "action": "screenshot"}, &shot)

	case "computer_click":
		var args struct {
			X            *int     `json:"x"`
			Y            *int     `json:"y"`
			Button       string   `json:"button"`
			Clicks       int      `json:"clicks"`
			Modifiers    []string `json:"modifiers"`
			CaptureAfter *bool    `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		if args.X == nil || args.Y == nil {
			return mcpErrorResult("x and y coordinates are required")
		}
		shot, phys, err := r.computer.Click(ctx, runID, *args.X, *args.Y, args.Button, args.Clicks, args.Modifiers, boolOrDefault(args.CaptureAfter, true))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":       true,
			"action":   "click",
			"x":        *args.X,
			"y":        *args.Y,
			"physical": phys,
			"button":   defaultStr(args.Button, "left"),
			"clicks":   max(args.Clicks, 1),
		}, shot)

	case "computer_move":
		var args struct {
			X            *int  `json:"x"`
			Y            *int  `json:"y"`
			CaptureAfter *bool `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		if args.X == nil || args.Y == nil {
			return mcpErrorResult("x and y coordinates are required")
		}
		shot, phys, err := r.computer.Move(ctx, runID, *args.X, *args.Y, boolOrDefault(args.CaptureAfter, false))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":       true,
			"action":   "move",
			"x":        *args.X,
			"y":        *args.Y,
			"physical": phys,
		}, shot)

	case "computer_drag":
		var args struct {
			StartX       *int   `json:"start_x"`
			StartY       *int   `json:"start_y"`
			EndX         *int   `json:"end_x"`
			EndY         *int   `json:"end_y"`
			Button       string `json:"button"`
			DurationMS   int    `json:"duration_ms"`
			CaptureAfter *bool  `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		if args.StartX == nil || args.StartY == nil || args.EndX == nil || args.EndY == nil {
			return mcpErrorResult("start_x, start_y, end_x, and end_y are required")
		}
		shot, err := r.computer.Drag(ctx, runID, *args.StartX, *args.StartY, *args.EndX, *args.EndY, args.Button, args.DurationMS, boolOrDefault(args.CaptureAfter, true))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":     true,
			"action": "drag",
			"from":   computer.Point{X: *args.StartX, Y: *args.StartY},
			"to":     computer.Point{X: *args.EndX, Y: *args.EndY},
		}, shot)

	case "computer_scroll":
		var args struct {
			X            *int   `json:"x"`
			Y            *int   `json:"y"`
			Direction    string `json:"direction"`
			Amount       int    `json:"amount"`
			CaptureAfter *bool  `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		if args.X == nil || args.Y == nil {
			return mcpErrorResult("x and y coordinates are required")
		}
		shot, err := r.computer.Scroll(ctx, runID, *args.X, *args.Y, args.Direction, args.Amount, boolOrDefault(args.CaptureAfter, true))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":        true,
			"action":    "scroll",
			"x":         *args.X,
			"y":         *args.Y,
			"direction": defaultStr(args.Direction, "down"),
			"amount":    max(args.Amount, 3),
		}, shot)

	case "computer_type":
		var args struct {
			Text         string `json:"text"`
			PressEnter   bool   `json:"press_enter"`
			CaptureAfter *bool  `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		if args.Text == "" {
			return mcpErrorResult("text is required")
		}
		shot, err := r.computer.TypeText(ctx, runID, args.Text, args.PressEnter, boolOrDefault(args.CaptureAfter, true))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":          true,
			"action":      "type",
			"length":      len([]rune(args.Text)),
			"press_enter": args.PressEnter,
		}, shot)

	case "computer_key":
		var args struct {
			Key          string `json:"key"`
			Repeat       int    `json:"repeat"`
			CaptureAfter *bool  `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		if strings.TrimSpace(args.Key) == "" {
			return mcpErrorResult("key is required")
		}
		shot, err := r.computer.KeyCombo(ctx, runID, args.Key, args.Repeat, boolOrDefault(args.CaptureAfter, true))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":     true,
			"action": "key",
			"key":    strings.TrimSpace(args.Key),
			"repeat": max(args.Repeat, 1),
		}, shot)

	case "computer_windows":
		var args struct {
			Action       string `json:"action"`
			Query        string `json:"query"`
			Handle       string `json:"handle"`
			CaptureAfter *bool  `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		act := strings.ToLower(strings.TrimSpace(args.Action))
		if act == "" {
			act = "list"
		}
		defaultCap := act != "list" && act != "minimize"
		list, win, shot, err := r.computer.Windows(ctx, runID, act, args.Query, args.Handle, boolOrDefault(args.CaptureAfter, defaultCap))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		if act == "list" {
			return mcpJSONResult(map[string]any{
				"ok":       true,
				"action":   "list",
				"count":    len(list),
				"monitors": computer.ListMonitors(),
				"windows":  list,
			})
		}
		return mcpScreenshotResult(map[string]any{
			"ok":     true,
			"action": act,
			"window": win,
		}, shot)

	case "computer_wait":
		var args struct {
			MS           int   `json:"ms"`
			CaptureAfter *bool `json:"capture_after"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
		ms := args.MS
		if ms <= 0 {
			ms = 1000
		}
		shot, err := r.computer.Wait(ctx, runID, ms, boolOrDefault(args.CaptureAfter, true))
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		return mcpScreenshotResult(map[string]any{
			"ok":     true,
			"action": "wait",
			"ms":     ms,
		}, shot)

	default:
		return mcpErrorResult("unknown computer tool: " + name)
	}
}

func defaultStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}
