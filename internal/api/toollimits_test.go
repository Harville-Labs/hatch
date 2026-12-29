package api_test

import (
	"context"
	"slices"
	"testing"
)

const maxToolText = 2048

func TestInstructionsAndToolDescriptionsFitWhatClientsShow(t *testing.T) {
	cs := setupHarness(t).connect(t, "ada")
	mustCall(t, cs, "get_setup", nil)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"the server's instructions": cs.InitializeResult().Instructions}
	for _, tool := range res.Tools {
		texts[tool.Name+"'s description"] = tool.Description
	}
	if _, account := texts["set_credential's description"]; !account {
		t.Fatal("the session doesn't list the account tools, so this test wouldn't cover them")
	}
	for name, text := range texts {
		if len(text) == 0 || len(text) > maxToolText {
			t.Errorf("%s holds %d bytes, want 1 to %d: Claude Code before v2.1.296 cuts the rest. Move what only one tool or field needs into that tool's description or that field's jsonschema tag, and shorten what is left", name, len(text), maxToolText)
		}
	}
	t.Logf("the instructions hold %d bytes", len(texts["the server's instructions"]))
}

func TestOnlyTheCoreToolsLoadUpfront(t *testing.T) {
	cs := setupHarness(t).connect(t, "ada")
	mustCall(t, cs, "get_setup", nil)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var upfront []string
	for _, tool := range res.Tools {
		if always, _ := tool.Meta["anthropic/alwaysLoad"].(bool); always {
			upfront = append(upfront, tool.Name)
		}
	}
	slices.Sort(upfront)
	if want := []string{"edit_file", "get_command", "get_setup", "read_file", "run_command"}; !slices.Equal(upfront, want) {
		t.Errorf("tools that load upfront = %v, want %v: each costs every conversation context, so leave the others for a client to find by search", upfront, want)
	}
}
