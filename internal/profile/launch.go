package profile

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

func (s Store) Run(name string, args ...string) error {
	return s.launch(name, args, syscall.LOCK_SH)
}

func (s Store) Login(name string, args ...string) error {
	return s.launch(name, append([]string{"login"}, args...), syscall.LOCK_EX)
}

func (s Store) launch(name string, args []string, mode int) error {
	if name != defaultProfile {
		lock, err := s.lock(name, mode)
		if err != nil {
			return err
		}
		defer lock.Close()
		if err := s.require(name); err != nil {
			return err
		}
	}
	path, err := exec.LookPath("codex")
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("codex was not found on PATH; install the Codex CLI first")
	}
	if err != nil {
		return err
	}
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if name != defaultProfile {
		cmd.Env = profileEnv(os.Environ(), s.home(name))
	}

	// Codex shares the foreground process group and receives terminal Ctrl+C
	// directly. Keep the wrapper alive to hold the lock until Codex exits.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	terminate := make(chan os.Signal, 1)
	signal.Notify(terminate, syscall.SIGTERM)
	defer signal.Stop(terminate)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch Codex: %w", err)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case sig := <-terminate:
				_ = cmd.Process.Signal(sig)
			case <-done:
				return
			}
		}
	}()
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit
		}
		return fmt.Errorf("launch Codex: %w", err)
	}
	return nil
}

func profileEnv(environment []string, home string) []string {
	env := make([]string, 0, len(environment)+1)
	for _, variable := range environment {
		key, _, _ := strings.Cut(variable, "=")
		switch key {
		case "CODEX_HOME", "CODEX_ACCESS_TOKEN", "CODEX_API_KEY", "OPENAI_API_KEY", "OPENAI_IDENTITY_TOKEN_FILE":
			// Prefer the selected profile's stored credentials.
		default:
			env = append(env, variable)
		}
	}
	return append(env, "CODEX_HOME="+home)
}
