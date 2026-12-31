package main

import (
	"bufio"
	"codex-switch/cx/internal/profile"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// menuPageSize keeps the picker to one screenful so the block always fits
// where it was painted.
const menuPageSize = 9

type terminal struct {
	input *bufio.Reader
	out   io.Writer
	color bool
}

func newTerminal() terminal {
	_, noColor := os.LookupEnv("NO_COLOR")
	return terminal{bufio.NewReader(os.Stdin), os.Stdout, !noColor}
}

func terminalState() (string, error) {
	cmd := exec.Command("stty", "-g")
	cmd.Stdin = os.Stdin
	state, err := cmd.Output()
	if err != nil {
		return "", errors.New("the picker needs an interactive terminal with stty; see cx --help for commands")
	}
	return strings.TrimSpace(string(state)), nil
}

func setTerminal(args ...string) error {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func (t terminal) style(code, text string) string {
	if !t.color {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (t terminal) ask(prompt string) (string, error) {
	fmt.Fprint(t.out, prompt)
	line, err := t.input.ReadString('\n')
	return strings.TrimSpace(line), err
}

// frame lays out one screen of the menu. Every line is redrawn over the
// previous frame, so the picker never switches to the alternate screen or
// clears the terminal the user was already reading.
func (t terminal) frame(title string, rows []string, actions string, selected, start, end int) []string {
	lines := []string{"", "  " + t.style("1;36", title), ""}
	for i := start; i < end; i++ {
		marker := " "
		if i == selected {
			marker = "›"
		}
		row := fmt.Sprintf("  %s  %d  %s", marker, i-start+1, rows[i])
		if i == selected {
			row = t.style("1;36", row)
		}
		lines = append(lines, row)
	}
	if len(rows) > menuPageSize {
		lines = append(lines, "", fmt.Sprintf("     %d–%d of %d", start+1, end, len(rows)))
	}
	lines = append(lines, "", "  "+t.style("2", "↑/↓ Move   Enter Select   1–9 Quick select"))
	if actions != "" {
		lines = append(lines, "  "+actions+"   Q Quit")
	} else {
		lines = append(lines, "  Q Cancel")
	}
	return lines
}

// draw repaints the menu in place and returns how many screen lines it owns,
// so the next frame knows how far to rewind before painting.
func (t terminal) draw(lines []string, previous int) int {
	var frame strings.Builder
	if previous > 0 {
		fmt.Fprintf(&frame, "\x1b[%dA\r", previous)
	}
	for _, line := range lines {
		frame.WriteString("\x1b[2K")
		frame.WriteString(line)
		frame.WriteString("\r\n")
	}
	// A shorter frame leaves the previous frame's tail on screen; blank it out.
	for i := len(lines); i < previous; i++ {
		frame.WriteString("\x1b[2K\r\n")
	}
	io.WriteString(t.out, frame.String())
	return max(len(lines), previous)
}

// erase removes the menu block and leaves earlier output and scrollback alone.
func (t terminal) erase(lines int) {
	if lines <= 0 {
		return
	}
	fmt.Fprintf(t.out, "\x1b[%dA\r\x1b[0J", lines)
}

func (t terminal) menu(title string, rows []string, actions string) (choice int, err error) {
	state, err := terminalState()
	if err != nil {
		return 0, err
	}
	if err := setTerminal("-icanon", "-echo", "-isig", "-ixon", "min", "1", "time", "0"); err != nil {
		return 0, fmt.Errorf("enable keyboard input: %w", err)
	}
	io.WriteString(t.out, "\x1b[?25l")
	drawn := 0
	defer func() {
		t.erase(drawn)
		io.WriteString(t.out, "\x1b[?25h")
		restoreErr := setTerminal(state)
		if err == nil && restoreErr != nil {
			err = fmt.Errorf("restore terminal: %w", restoreErr)
		}
	}()

	selected := 0
	for {
		start := selected / menuPageSize * menuPageSize
		end := min(start+menuPageSize, len(rows))
		drawn = t.draw(t.frame(title, rows, actions, selected, start, end), drawn)

		key, err := t.readKey()
		if err != nil {
			return 0, err
		}
		switch {
		case key == 'k':
			selected = (selected + len(rows) - 1) % len(rows)
		case key == 'j':
			selected = (selected + 1) % len(rows)
		case key == '\r' || key == '\n':
			return selected, nil
		case key >= '1' && key <= '9':
			index := start + int(key-'1')
			if index < end {
				return index, nil
			}
		case key == 'q' || key == 'Q' || key == 3 || key == 4:
			return 0, io.EOF
		case (key == 'a' || key == 'A') && actions != "":
			return -1, nil
		case (key == 'd' || key == 'D') && actions != "" && len(rows) > 1:
			return -2, nil
		}
	}
}

func (t terminal) readKey() (byte, error) {
	key, err := t.input.ReadByte()
	if err != nil || key != 27 {
		return key, err
	}
	prefix, err := t.input.ReadByte()
	if err != nil || (prefix != '[' && prefix != 'O') {
		return 0, err
	}
	direction, err := t.input.ReadByte()
	switch direction {
	case 'A':
		return 'k', err
	case 'B':
		return 'j', err
	}
	return 0, err
}

func (t terminal) pick(s profile.Store) error {
	if os.Getenv("TERM") == "dumb" {
		return errors.New("the picker needs an ANSI terminal; see cx --help for commands")
	}
	for {
		names, err := s.List()
		if err != nil {
			return err
		}
		labels := append([]string(nil), names...)
		labels[0] = "Default Codex"
		actions := "A Add profile"
		if len(names) > 1 {
			actions += "   D Delete profile"
		}
		choice, err := t.menu("Codex Switch", labels, actions)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch choice {
		case -1:
			err = t.add(s)
		case -2:
			err = t.pickDelete(s, names[1:])
		default:
			return s.Run(names[choice])
		}
		if errors.Is(err, io.EOF) {
			continue
		}
		if err != nil {
			return err
		}
	}
}

func (t terminal) add(s profile.Store) error {
	name, err := t.ask("New profile name (blank to cancel): ")
	if err != nil || name == "" {
		return err
	}
	if err := s.Add(name); err != nil {
		return err
	}
	choice, err := t.menu("Sign in to "+name, []string{"Sign in with ChatGPT", "Later"}, "")
	if err == nil && choice == 0 {
		return s.Login(name)
	}
	return err
}

func (t terminal) pickDelete(s profile.Store, names []string) error {
	choice, err := t.menu("Delete a profile", names, "")
	if err != nil {
		return err
	}
	name := names[choice]
	choice, err = t.menu("Delete "+name+" and all its local data?", []string{"Cancel", "Delete profile"}, "")
	if err != nil || choice == 0 {
		return err
	}
	return s.Remove(name)
}

func (t terminal) remove(s profile.Store, name string) error {
	if err := profile.ValidateName(name); err != nil {
		return err
	}
	answer, err := t.ask(fmt.Sprintf("Delete %q and all its local data? [y/N] ", name))
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes") {
		if err := s.Remove(name); err != nil {
			return err
		}
		fmt.Fprintf(t.out, "Deleted %s.\n", name)
	}
	return nil
}
