// Package computer is hatch-computer, the MCP server agents run inside a
// workspace to see and drive its desktop. Plan turns one tool call into a
// Step; the server carries the Step out on a Desktop.
package computer

import (
	"errors"
	"fmt"
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Input is the computer tool's arguments, named as in Anthropic's computer use tool.
type Input struct {
	Action          string  `json:"action" jsonschema:"one of: screenshot, zoom, cursor_position, mouse_move, left_click, right_click, middle_click, double_click, triple_click, left_click_drag, left_mouse_down, left_mouse_up, scroll, key, hold_key, type, wait"`
	Coordinate      []int   `json:"coordinate,omitempty" jsonschema:"[x, y] in screen pixels from the top left: where to move, click or scroll, or where a drag ends"`
	StartCoordinate []int   `json:"start_coordinate,omitempty" jsonschema:"[x, y] where left_click_drag starts"`
	Text            string  `json:"text,omitempty" jsonschema:"type: the text to type. key and hold_key: xdotool key names, a chord joined by + such as ctrl+shift+t, several separated by spaces. Clicks and scroll: modifier keys to hold, such as shift or ctrl+alt"`
	ScrollDirection string  `json:"scroll_direction,omitempty" jsonschema:"up, down, left or right"`
	ScrollAmount    int     `json:"scroll_amount,omitempty" jsonschema:"scroll wheel clicks, 1 to 30; default 3"`
	Duration        float64 `json:"duration,omitempty" jsonschema:"seconds, up to 30: how long hold_key holds or wait waits"`
	Region          []int   `json:"region,omitempty" jsonschema:"[x0, y0, x1, y1]: the part of the screen zoom returns"`
}

// Step is what one call does: run xdotool with Xdotool, wait, capture a
// region of the screen, or read the pointer.
type Step struct {
	Xdotool []string
	Wait    time.Duration
	Capture image.Rectangle
	Pointer bool
}

const (
	maxDuration     = 30 * time.Second
	maxScroll       = 30
	maxTyped        = 10000
	defaultScroll   = 3
	clickDelay      = "80"
	typeDelay       = "12"
	dragPause       = "0.1"
	ScreenshotLimit = 4096
)

var (
	ErrUnknownAction = errors.New("unknown action")
	ErrArgument      = errors.New("invalid argument")
)

type planner func(Input, image.Point) (Step, error)

var actions = map[string]planner{
	"screenshot":      func(_ Input, size image.Point) (Step, error) { return Step{Capture: image.Rectangle{Max: size}}, nil },
	"zoom":            zoom,
	"cursor_position": func(Input, image.Point) (Step, error) { return Step{Pointer: true}, nil },
	"mouse_move":      mouseMove,
	"left_click":      click(1, 1),
	"right_click":     click(3, 1),
	"middle_click":    click(2, 1),
	"double_click":    click(1, 2),
	"triple_click":    click(1, 3),
	"left_click_drag": drag,
	"left_mouse_down": func(Input, image.Point) (Step, error) { return Step{Xdotool: []string{"mousedown", "1"}}, nil },
	"left_mouse_up":   func(Input, image.Point) (Step, error) { return Step{Xdotool: []string{"mouseup", "1"}}, nil },
	"scroll":          scroll,
	"key":             key,
	"hold_key":        holdKey,
	"type":            typeText,
	"wait":            wait,
}

// Actions lists every action the computer tool takes.
func Actions() []string {
	names := make([]string, 0, len(actions))
	for name := range actions {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Plan checks in against a screen of size and returns the step that carries it out.
func Plan(in Input, size image.Point) (Step, error) {
	p, ok := actions[in.Action]
	if !ok {
		return Step{}, fmt.Errorf("%w %q; use one of: %s", ErrUnknownAction, in.Action, strings.Join(Actions(), ", "))
	}
	return p(in, size)
}

func point(name string, xy []int, size image.Point) (image.Point, error) {
	if len(xy) != 2 {
		return image.Point{}, fmt.Errorf("%w: %s must be [x, y]", ErrArgument, name)
	}
	p := image.Pt(xy[0], xy[1])
	if !p.In(image.Rectangle{Max: size}) {
		return image.Point{}, fmt.Errorf("%w: %s %v is off the %dx%d screen", ErrArgument, name, xy, size.X, size.Y)
	}
	return p, nil
}

func moveTo(p image.Point) []string {
	return []string{"mousemove", strconv.Itoa(p.X), strconv.Itoa(p.Y)}
}

// moveFirst moves to the coordinate when one is given; without one the
// action happens where the pointer is.
func moveFirst(in Input, size image.Point) ([]string, error) {
	if in.Coordinate == nil {
		return nil, nil
	}
	p, err := point("coordinate", in.Coordinate, size)
	if err != nil {
		return nil, err
	}
	return moveTo(p), nil
}

func mouseMove(in Input, size image.Point) (Step, error) {
	if in.Coordinate == nil {
		return Step{}, fmt.Errorf("%w: mouse_move needs coordinate", ErrArgument)
	}
	args, err := moveFirst(in, size)
	return Step{Xdotool: args}, err
}

func click(button, times int) planner {
	return func(in Input, size image.Point) (Step, error) {
		args, err := moveFirst(in, size)
		if err != nil {
			return Step{}, err
		}
		args = append(args, "click", "--repeat", strconv.Itoa(times), "--delay", clickDelay, strconv.Itoa(button))
		return withModifiers(in.Text, args)
	}
}

func drag(in Input, size image.Point) (Step, error) {
	from, err := point("start_coordinate", in.StartCoordinate, size)
	if err != nil {
		return Step{}, err
	}
	to, err := point("coordinate", in.Coordinate, size)
	if err != nil {
		return Step{}, err
	}
	// Window managers and toolkits start a drag on motion after the press,
	// so the pointer passes the midpoint with pauses before it lands.
	mid := from.Add(to).Div(2)
	args := slices.Concat(moveTo(from), []string{"mousedown", "1", "sleep", dragPause}, moveTo(mid),
		[]string{"sleep", dragPause}, moveTo(to), []string{"sleep", dragPause, "mouseup", "1"})
	return withModifiers(in.Text, args)
}

var wheel = map[string]string{"up": "4", "down": "5", "left": "6", "right": "7"}

func scroll(in Input, size image.Point) (Step, error) {
	button, ok := wheel[in.ScrollDirection]
	if !ok {
		return Step{}, fmt.Errorf("%w: scroll_direction must be up, down, left or right", ErrArgument)
	}
	amount := in.ScrollAmount
	if amount == 0 {
		amount = defaultScroll
	}
	if amount < 1 || amount > maxScroll {
		return Step{}, fmt.Errorf("%w: scroll_amount must be 1 to %d", ErrArgument, maxScroll)
	}
	args, err := moveFirst(in, size)
	if err != nil {
		return Step{}, err
	}
	return withModifiers(in.Text, append(args, "click", "--repeat", strconv.Itoa(amount), button))
}

func key(in Input, _ image.Point) (Step, error) {
	keys, err := parseKeys(in.Text)
	if err != nil {
		return Step{}, err
	}
	return Step{Xdotool: append([]string{"key", "--delay", clickDelay}, keys...)}, nil
}

func holdKey(in Input, _ image.Point) (Step, error) {
	keys, err := parseKeys(in.Text)
	if err != nil {
		return Step{}, err
	}
	d, err := duration(in.Duration)
	if err != nil {
		return Step{}, err
	}
	args := slices.Concat([]string{"keydown"}, keys, []string{"sleep", strconv.FormatFloat(d.Seconds(), 'f', -1, 64), "keyup"}, keys)
	return Step{Xdotool: args}, nil
}

func typeText(in Input, _ image.Point) (Step, error) {
	if in.Text == "" || len(in.Text) > maxTyped {
		return Step{}, fmt.Errorf("%w: type needs text of 1 to %d bytes", ErrArgument, maxTyped)
	}
	return Step{Xdotool: []string{"type", "--delay", typeDelay, "--", in.Text}}, nil
}

func wait(in Input, _ image.Point) (Step, error) {
	d, err := duration(in.Duration)
	return Step{Wait: d}, err
}

func zoom(in Input, size image.Point) (Step, error) {
	if len(in.Region) != 4 {
		return Step{}, fmt.Errorf("%w: region must be [x0, y0, x1, y1]", ErrArgument)
	}
	r := image.Rect(in.Region[0], in.Region[1], in.Region[2], in.Region[3])
	if r.Empty() || !r.In(image.Rectangle{Max: size}) || r.Min.X != in.Region[0] || r.Min.Y != in.Region[1] {
		return Step{}, fmt.Errorf("%w: region %v must have x0 < x1 and y0 < y1 and lie on the %dx%d screen", ErrArgument, in.Region, size.X, size.Y)
	}
	return Step{Capture: r}, nil
}

func duration(seconds float64) (time.Duration, error) {
	d := time.Duration(seconds * float64(time.Second))
	if d <= 0 || d > maxDuration {
		return 0, fmt.Errorf("%w: duration must be more than 0 and at most %s", ErrArgument, maxDuration)
	}
	return d, nil
}

func withModifiers(text string, args []string) (Step, error) {
	if text == "" {
		return Step{Xdotool: args}, nil
	}
	mods, err := parseKeys(text)
	if err != nil {
		return Step{}, err
	}
	return Step{Xdotool: slices.Concat([]string{"keydown"}, mods, args, []string{"keyup"}, mods)}, nil
}

var keyName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// aliases maps names models often use to X keysym names.
var aliases = map[string]string{
	"enter": "Return", "return": "Return", "esc": "Escape", "escape": "Escape", "backspace": "BackSpace",
	"del": "Delete", "delete": "Delete", "pageup": "Page_Up", "pagedown": "Page_Down", "tab": "Tab",
	"cmd": "super", "command": "super", "win": "super", "windows": "super", "meta": "super", "option": "alt",
	"control": "ctrl", "arrowup": "Up", "arrowdown": "Down", "arrowleft": "Left", "arrowright": "Right",
}

// parseKeys reads space-separated chords such as ctrl+shift+t. Only key
// names reach xdotool, so no argument can read as one of its options.
func parseKeys(text string) ([]string, error) {
	chords := strings.Fields(text)
	if len(chords) == 0 {
		return nil, fmt.Errorf("%w: text must name a key, such as Return or ctrl+shift+t", ErrArgument)
	}
	for i, chord := range chords {
		parts := strings.Split(chord, "+")
		for j, part := range parts {
			if !keyName.MatchString(part) {
				return nil, fmt.Errorf("%w: %q is not a key name; use X keysym names such as Return, Escape, F5 or a, joined by +", ErrArgument, chord)
			}
			if alias, ok := aliases[strings.ToLower(part)]; ok {
				parts[j] = alias
			}
		}
		chords[i] = strings.Join(parts, "+")
	}
	return chords, nil
}
