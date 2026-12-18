package harness

import "testing"

func TestSignedInReadsEachCLIsStatusAnswer(t *testing.T) {
	for _, tc := range []struct {
		harness string
		code    int
		out     string
		want    bool
		err     bool
	}{
		{"claude", 0, `{"loggedIn": true}`, true, false},
		{"claude", 1, `{"loggedIn": false}`, false, false},
		{"codex", 1, "Not logged in", false, false},
		{"codex", 2, "", false, true},
		{"opencode", 0, "No authenticated integrations", false, false},
		{"opencode", 0, "OpenRouter  API key  stored", true, false},
	} {
		h, err := Named(tc.harness)
		if err != nil {
			t.Fatal(err)
		}
		got, err := h.SignedIn(tc.code, []byte(tc.out))
		if got != tc.want || (err != nil) != tc.err {
			t.Errorf("%s exit %d %q: SignedIn = %v, %v", tc.harness, tc.code, tc.out, got, err)
		}
	}
}

func TestArgsResumeTheSessionOnAFollowUp(t *testing.T) {
	for name, want := range map[string]string{"claude": "--resume", "codex": "resume", "opencode": "--session"} {
		h, _ := Named(name)
		args := h.Args("s-1")
		if args[len(args)-1] != "s-1" && args[len(args)-2] != "s-1" {
			t.Errorf("%s follow-up args %q don't name the session", name, args)
		}
		found := false
		for _, a := range args {
			found = found || a == want
		}
		if !found {
			t.Errorf("%s follow-up args %q lack %s", name, args, want)
		}
		for _, a := range h.Args("") {
			if a == want {
				t.Errorf("%s first-turn args %q resume", name, h.Args(""))
			}
		}
	}
}
