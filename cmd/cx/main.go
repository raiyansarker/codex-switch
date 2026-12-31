package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"codex-switch/cx/internal/profile"
)

var version = "dev"

const usage = `Usage:
  cx                         Open the profile picker
  cx add <name>              Create an empty profile
  cx list                    List available profiles
  cx login <name> [args...]   Sign in using Codex
  cx run <name> [args...]     Launch Codex with optional arguments
  cx delete <name> [--yes]    Delete a managed profile and its data
  cx usage [name] [--json]    Show ChatGPT plan usage left per profile
  cx start [name...] [--dry-run] [--json]
                              Start every account's 5-hour plan window
  cx share [name...]         Link chat sessions across profiles
  cx chats [query]           List shared sessions to resume from any profile
  cx --version               Print the launcher version

Use "default" to launch Codex with your usual environment.
`

func main() {
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			os.Exit(128 + int(status.Signal()))
		}
		os.Exit(exit.ExitCode())
	}
	fmt.Fprintln(os.Stderr, "cx:", err)
	os.Exit(1)
}

func run(args []string) error {
	if len(args) == 1 {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Print(usage)
			return nil
		case "-v", "--version", "version":
			fmt.Println("cx", version)
			return nil
		}
	}

	s, err := profile.Open()
	if err != nil {
		return err
	}
	ui := newTerminal()
	if len(args) == 0 {
		return ui.pick(s)
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: cx list")
		}
		names, err := s.List()
		if err != nil {
			return err
		}
		for _, name := range names {
			fmt.Println(name)
		}
		return nil
	case "add":
		if len(args) != 2 {
			return errors.New("usage: cx add <name>")
		}
		if err := s.Add(args[1]); err != nil {
			return err
		}
		fmt.Printf("Created %s. Sign in with cx login %s.\n", args[1], args[1])
		return nil
	case "delete":
		if len(args) < 2 || len(args) > 3 || (len(args) == 3 && args[2] != "--yes") {
			return errors.New("usage: cx delete <name> [--yes]")
		}
		if len(args) == 3 {
			return s.Remove(args[1])
		}
		if _, err := terminalState(); err != nil {
			return errors.New("deletion needs a terminal confirmation or --yes")
		}
		return ui.remove(s, args[1])
	case "usage":
		return s.RunUsage(args[1:])
	case "start":
		return s.RunStart(args[1:])
	case "share":
		return s.RunShare(args[1:])
	case "chats":
		return s.RunChats(args[1:])
	case "run", "login":
		if len(args) < 2 {
			return fmt.Errorf("usage: cx %s <name> [args...]", args[0])
		}
		forward := args[2:]
		if len(forward) > 0 && forward[0] == "--" {
			forward = forward[1:]
		}
		if args[0] == "login" {
			return s.Login(args[1], forward...)
		}
		return s.Run(args[1], forward...)
	default:
		return fmt.Errorf("unknown command %q; see cx --help", args[0])
	}
}
