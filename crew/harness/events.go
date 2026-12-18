package harness

import (
	"encoding/json"
	"strings"
)

// Event is what one line of a harness's output says. Text is something the
// agent said, Progress a step it took, Answer its final answer for the turn,
// and Error why the turn failed. Done marks the end of the turn.
type Event struct {
	Session  string
	Text     string
	Progress string
	Answer   string
	Error    string
	Done     bool
}

type claudeLine struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	SessionID string `json:"session_id"`
	Result    string `json:"result"`
	IsError   bool   `json:"is_error"`
	Message   struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Name string `json:"name"`
		} `json:"content"`
	} `json:"message"`
}

// claudeEvent reads `claude -p --output-format stream-json`: a system init
// line with the session, assistant messages whose content is text and
// tool_use blocks, and a result line that ends the turn.
func claudeEvent(line []byte) Event {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil {
		return Event{}
	}
	e := Event{Session: l.SessionID}
	switch l.Type {
	case "assistant":
		var steps []string
		for _, c := range l.Message.Content {
			switch c.Type {
			case "text":
				e.Text = c.Text
			case "tool_use":
				steps = append(steps, "used "+c.Name)
			}
		}
		e.Progress = strings.Join(steps, ", ")
	case "result":
		e.Done = true
		if l.IsError {
			e.Error = firstNonEmpty(l.Result, l.Subtype, "the turn failed")
		} else {
			e.Answer = l.Result
		}
	}
	return e
}

type codexLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    struct {
		Message string `json:"message"`
	} `json:"error"`
	Item struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Phase   string `json:"phase"`
		Command string `json:"command"`
	} `json:"item"`
}

// codexEvent reads `codex exec --json`: thread.started with the session,
// item events for messages and commands, and turn.completed or turn.failed.
func codexEvent(line []byte) Event {
	var l codexLine
	if json.Unmarshal(line, &l) != nil {
		return Event{}
	}
	switch l.Type {
	case "thread.started":
		return Event{Session: l.ThreadID}
	case "item.started":
		if l.Item.Type == "command_execution" {
			return Event{Progress: "ran " + l.Item.Command}
		}
	case "item.completed":
		switch l.Item.Type {
		case "agent_message":
			if l.Item.Phase == "final_answer" {
				return Event{Text: l.Item.Text, Answer: l.Item.Text}
			}
			return Event{Text: l.Item.Text}
		case "command_execution":
			return Event{}
		case "":
		default:
			return Event{Progress: strings.ReplaceAll(l.Item.Type, "_", " ")}
		}
	case "turn.completed":
		return Event{Done: true}
	case "turn.failed":
		return Event{Done: true, Error: firstNonEmpty(l.Error.Message, "the turn failed")}
	case "error":
		return Event{Error: firstNonEmpty(l.Message, l.Error.Message, "codex reported an error")}
	}
	return Event{}
}

type opencodeLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Part      struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Tool   string `json:"tool"`
		Reason string `json:"reason"`
	} `json:"part"`
	Error json.RawMessage `json:"error"`
}

type opencodeError struct {
	Name string `json:"name"`
	Data struct {
		Message string `json:"message"`
	} `json:"data"`
	Message string `json:"message"`
}

// opencodeEvent reads `opencode run --format json`: every line names the
// session; text and tool_use parts are what the agent did, an error line why
// it failed, and a step_finish whose reason is stop ends the turn.
func opencodeEvent(line []byte) Event {
	var l opencodeLine
	if json.Unmarshal(line, &l) != nil {
		return Event{}
	}
	e := Event{Session: l.SessionID}
	switch l.Type {
	case "text":
		e.Text = l.Part.Text
	case "tool_use":
		e.Progress = "used " + l.Part.Tool
	case "step_finish":
		e.Done = l.Part.Reason == "stop"
	case "error":
		var oe opencodeError
		_ = json.Unmarshal(l.Error, &oe)
		e.Error = firstNonEmpty(oe.Data.Message, oe.Message, oe.Name, "opencode reported an error")
	}
	return e
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
