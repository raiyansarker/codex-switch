package main

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadKey(t *testing.T) {
	for _, test := range []struct {
		name string
		keys string
		want byte
	}{
		{"quick selection", "3", '3'},
		{"add", "A", 'A'},
		{"arrow up", "\x1b[A", 'k'},
		{"arrow down", "\x1b[B", 'j'},
		{"application cursor down", "\x1bOB", 'j'},
		{"enter", "\r", '\r'},
	} {
		t.Run(test.name, func(t *testing.T) {
			ui := terminal{input: bufio.NewReader(strings.NewReader(test.keys))}
			got, err := ui.readKey()
			if err != nil || got != test.want {
				t.Fatalf("readKey() = %q, %v; want %q", got, err, test.want)
			}
		})
	}
}

func testTerminal(input string) (terminal, *strings.Builder) {
	out := &strings.Builder{}
	return terminal{input: bufio.NewReader(strings.NewReader(input)), out: out}, out
}

func TestDrawRepaintsInPlace(t *testing.T) {
	ui, out := testTerminal("")
	if got := ui.draw([]string{"a", "b"}, 0); got != 2 {
		t.Fatalf("first draw returned %d lines, want 2", got)
	}
	if strings.Contains(out.String(), "\x1b[") && strings.Contains(out.String(), "A\r") {
		t.Fatalf("first frame rewound the cursor: %q", out.String())
	}
	out.Reset()
	ui.draw([]string{"a", "b", "c"}, 2)
	if !strings.HasPrefix(out.String(), "\x1b[2A\r") {
		t.Fatalf("second frame = %q, want it to rewind two lines first", out.String())
	}
	if strings.Count(out.String(), "\x1b[2K") != 3 {
		t.Fatalf("second frame = %q, want every line cleared before painting", out.String())
	}
}

func TestDrawBlanksShorterFramesTail(t *testing.T) {
	ui, out := testTerminal("")
	if got := ui.draw([]string{"a", "b", "c"}, 3); got != 3 {
		t.Fatalf("draw returned %d lines, want 3", got)
	}
	out.Reset()
	if got := ui.draw([]string{"a"}, 3); got != 3 {
		t.Fatalf("shorter draw returned %d lines, want the block to stay 3 tall", got)
	}
	if strings.Count(out.String(), "\x1b[2K") != 3 {
		t.Fatalf("draw = %q, want one painted line plus two blanked ones", out.String())
	}
}

func TestEraseKeepsEarlierOutput(t *testing.T) {
	ui, out := testTerminal("")
	ui.erase(4)
	if got := out.String(); got != "\x1b[4A\r\x1b[0J" {
		t.Fatalf("erase(4) = %q, want a rewind and a clear to the end of the menu block", got)
	}
	out.Reset()
	ui.erase(0)
	if out.String() != "" {
		t.Fatalf("erase(0) = %q, want no output", out.String())
	}
}

// The picker used to switch to the alternate screen and clear everything the
// user had been reading. Guard against a regression.
func TestFrameAvoidsScreenTakeover(t *testing.T) {
	ui, _ := testTerminal("")
	rows := []string{"Default Codex", "work", "uni"}
	for _, color := range []bool{false, true} {
		ui.color = color
		rendered := strings.Join(ui.frame("Codex Switch", rows, "A Add profile", 1, 0, len(rows)), "\n")
		for _, banned := range []string{"\x1b[?1049h", "\x1b[?1049l", "\x1b[2J", "\x1b[H"} {
			if strings.Contains(rendered, banned) {
				t.Fatalf("frame with color=%v contains %q", color, banned)
			}
		}
	}
}

func TestFramePaginationAndActions(t *testing.T) {
	ui, _ := testTerminal("")
	rows := make([]string, 12)
	for i := range rows {
		rows[i] = "profile"
	}
	first := strings.Join(ui.frame("Codex Switch", rows, "A Add profile", 0, 0, 9), "\n")
	if !strings.Contains(first, "1–9 of 12") {
		t.Fatalf("first page = %q, want the page range", first)
	}
	if !strings.Contains(first, "A Add profile   Q Quit") {
		t.Fatalf("first page = %q, want the actions row", first)
	}
	last := strings.Join(ui.frame("Codex Switch", rows, "A Add profile", 9, 9, 12), "\n")
	if !strings.Contains(last, "10–12 of 12") {
		t.Fatalf("last page = %q, want the page range", last)
	}
	plain := strings.Join(ui.frame("Delete a profile", rows[:2], "", 0, 0, 2), "\n")
	if !strings.Contains(plain, "Q Cancel") {
		t.Fatalf("actionless menu = %q, want a cancel hint", plain)
	}
}
