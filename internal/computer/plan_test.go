package computer_test

import (
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/computer"
)

var screenSize = image.Pt(1280, 800)

func TestEveryActionPlansTheInputItNeeds(t *testing.T) {
	tests := []struct {
		in   computer.Input
		want []string
	}{
		{computer.Input{Action: "mouse_move", Coordinate: []int{10, 20}}, []string{"mousemove", "10", "20"}},
		{computer.Input{Action: "left_click", Coordinate: []int{5, 6}}, []string{"mousemove", "5", "6", "click", "--repeat", "1", "--delay", "80", "1"}},
		{computer.Input{Action: "left_click"}, []string{"click", "--repeat", "1", "--delay", "80", "1"}},
		{computer.Input{Action: "right_click"}, []string{"click", "--repeat", "1", "--delay", "80", "3"}},
		{computer.Input{Action: "middle_click"}, []string{"click", "--repeat", "1", "--delay", "80", "2"}},
		{computer.Input{Action: "double_click"}, []string{"click", "--repeat", "2", "--delay", "80", "1"}},
		{computer.Input{Action: "triple_click"}, []string{"click", "--repeat", "3", "--delay", "80", "1"}},
		{computer.Input{Action: "left_click", Text: "shift"}, []string{"keydown", "shift", "click", "--repeat", "1", "--delay", "80", "1", "keyup", "shift"}},
		{computer.Input{Action: "left_click_drag", StartCoordinate: []int{0, 0}, Coordinate: []int{100, 50}},
			[]string{"mousemove", "0", "0", "mousedown", "1", "sleep", "0.1", "mousemove", "50", "25", "sleep", "0.1", "mousemove", "100", "50", "sleep", "0.1", "mouseup", "1"}},
		{computer.Input{Action: "left_mouse_down"}, []string{"mousedown", "1"}},
		{computer.Input{Action: "left_mouse_up"}, []string{"mouseup", "1"}},
		{computer.Input{Action: "scroll", ScrollDirection: "up"}, []string{"click", "--repeat", "3", "4"}},
		{computer.Input{Action: "scroll", ScrollDirection: "down", ScrollAmount: 2, Coordinate: []int{1, 1}}, []string{"mousemove", "1", "1", "click", "--repeat", "2", "5"}},
		{computer.Input{Action: "scroll", ScrollDirection: "left", ScrollAmount: 1}, []string{"click", "--repeat", "1", "6"}},
		{computer.Input{Action: "scroll", ScrollDirection: "right", ScrollAmount: 1}, []string{"click", "--repeat", "1", "7"}},
		{computer.Input{Action: "key", Text: "ctrl+shift+t Enter"}, []string{"key", "--delay", "80", "ctrl+shift+t", "Return"}},
		{computer.Input{Action: "key", Text: "cmd+a"}, []string{"key", "--delay", "80", "super+a"}},
		{computer.Input{Action: "hold_key", Text: "shift", Duration: 1.5}, []string{"keydown", "shift", "sleep", "1.5", "keyup", "shift"}},
		{computer.Input{Action: "type", Text: "-rf hello"}, []string{"type", "--delay", "12", "--", "-rf hello"}},
	}
	for _, tt := range tests {
		t.Run(tt.in.Action+" "+strings.Join(tt.want, " "), func(t *testing.T) {
			step, err := computer.Plan(tt.in, screenSize)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(step.Xdotool, tt.want) {
				t.Fatalf("xdotool %q, want %q", step.Xdotool, tt.want)
			}
		})
	}
}

func TestScreenActionsCaptureOrReadThePointer(t *testing.T) {
	shot, _ := computer.Plan(computer.Input{Action: "screenshot"}, screenSize)
	if shot.Capture != image.Rect(0, 0, 1280, 800) || shot.Xdotool != nil {
		t.Fatalf("screenshot = %+v, want the whole screen", shot)
	}
	zoom, err := computer.Plan(computer.Input{Action: "zoom", Region: []int{10, 20, 110, 70}}, screenSize)
	if err != nil || zoom.Capture != image.Rect(10, 20, 110, 70) {
		t.Fatalf("zoom = %+v, %v", zoom, err)
	}
	if p, _ := computer.Plan(computer.Input{Action: "cursor_position"}, screenSize); !p.Pointer {
		t.Fatal("cursor_position doesn't read the pointer")
	}
	if w, _ := computer.Plan(computer.Input{Action: "wait", Duration: 0.25}, screenSize); w.Wait != 250*time.Millisecond {
		t.Fatalf("wait = %s", w.Wait)
	}
}

func TestPlanRefusesBadArguments(t *testing.T) {
	tests := []computer.Input{
		{Action: "launch_missiles"},
		{Action: "mouse_move"},
		{Action: "mouse_move", Coordinate: []int{1280, 0}},
		{Action: "left_click", Coordinate: []int{-1, 0}},
		{Action: "left_click", Coordinate: []int{1}},
		{Action: "left_click_drag", Coordinate: []int{1, 1}},
		{Action: "scroll", ScrollDirection: "sideways"},
		{Action: "scroll", ScrollDirection: "up", ScrollAmount: 31},
		{Action: "key"},
		{Action: "key", Text: "--window 1 a"},
		{Action: "key", Text: "ctrl+;"},
		{Action: "left_click", Text: "-shift"},
		{Action: "hold_key", Text: "a"},
		{Action: "hold_key", Text: "a", Duration: 31},
		{Action: "type"},
		{Action: "type", Text: strings.Repeat("a", 10001)},
		{Action: "wait", Duration: -1},
		{Action: "zoom", Region: []int{10, 10, 5, 20}},
		{Action: "zoom", Region: []int{0, 0, 1281, 10}},
		{Action: "zoom"},
	}
	for _, in := range tests {
		if step, err := computer.Plan(in, screenSize); !errors.Is(err, computer.ErrArgument) && !errors.Is(err, computer.ErrUnknownAction) {
			t.Errorf("Plan(%+v) = %+v, %v; want a refusal", in, step, err)
		}
	}
}
