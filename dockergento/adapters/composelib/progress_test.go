package composelib

import "testing"

// TestProgressIsTheFullDisplayOnATerminalUnlessCOMPOSE_ANSISaysOtherwise: Compose v5 reports to
// nothing unless it is handed a display, so which one it gets is hm's to decide. A terminal gets
// the full display and anything else plain lines, as with Compose v2; `COMPOSE_ANSI` wins both
// ways, and a value it does not know leaves the decision to the terminal.
func TestProgressIsTheFullDisplayOnATerminalUnlessCOMPOSE_ANSISaysOtherwise(t *testing.T) {
	cases := []struct {
		name     string
		ansi     string
		terminal bool
		full     bool
	}{
		{"unset, on a terminal", "", true, true},
		{"unset, through a pipe", "", false, false},
		{"auto, on a terminal", "auto", true, true},
		{"auto, through a pipe", "auto", false, false},
		{"never, on a terminal", "never", true, false},
		{"never, through a pipe", "never", false, false},
		{"always, on a terminal", "always", true, true},
		{"always, through a pipe", "always", false, true},
		{"unknown, on a terminal", "sometimes", true, true},
		{"unknown, through a pipe", "sometimes", false, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := fullProgress(c.ansi, c.terminal); got != c.full {
				t.Fatalf("fullProgress(%q, terminal=%v) = %v, want %v", c.ansi, c.terminal, got, c.full)
			}
		})
	}
}
