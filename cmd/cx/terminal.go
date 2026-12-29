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

type terminal struct {
	input *bufio.Reader
	color bool
}

func newTerminal() terminal {
	_, noColor := os.LookupEnv("NO_COLOR")
	return terminal{bufio.NewReader(os.Stdin), !noColor}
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
	fmt.Print(prompt)
	line, err := t.input.ReadString('\n')
	return strings.TrimSpace(line), err
}

func (t terminal) menu(title string, rows []string, actions string) (choice int, err error) {
	state, err := terminalState()
	if err != nil {
		return 0, err
	}
	if err := setTerminal("-icanon", "-echo", "-isig", "-ixon", "min", "1", "time", "0"); err != nil {
		return 0, fmt.Errorf("enable keyboard input: %w", err)
	}
	fmt.Print("\x1b[?1049h\x1b[?25l")
	defer func() {
		fmt.Print("\x1b[?25h\x1b[?1049l")
		restoreErr := setTerminal(state)
		if err == nil && restoreErr != nil {
			err = fmt.Errorf("restore terminal: %w", restoreErr)
		}
	}()

	const pageSize = 9
	selected := 0
	for {
		start := selected / pageSize * pageSize
		end := min(start+pageSize, len(rows))
		var view strings.Builder
		fmt.Fprintf(&view, "\x1b[H\x1b[2J\n  %s\n\n", t.style("1;36", title))
		for i := start; i < end; i++ {
			marker := " "
			if i == selected {
				marker = "›"
			}
			row := fmt.Sprintf("  %s  %d  %s", marker, i-start+1, rows[i])
			if i == selected {
				row = t.style("1;36", row)
			}
			fmt.Fprintln(&view, row)
		}
		if len(rows) > pageSize {
			fmt.Fprintf(&view, "\n     %d–%d of %d\n", start+1, end, len(rows))
		}
		fmt.Fprintf(&view, "\n  %s\n", t.style("2", "↑/↓ Move   Enter Select   1–9 Quick select"))
		if actions != "" {
			fmt.Fprintf(&view, "  %s   Q Quit\n", actions)
		} else {
			fmt.Fprintln(&view, "  Q Cancel")
		}
		fmt.Print(view.String())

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
		fmt.Printf("Deleted %s.\n", name)
	}
	return nil
}
