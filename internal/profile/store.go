package profile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

const defaultProfile = "default"

type Store struct {
	root string
}

func Open() (Store, error) {
	if root := os.Getenv("CODEX_PROFILES_HOME"); root != "" {
		if !filepath.IsAbs(root) {
			return Store{}, errors.New("CODEX_PROFILES_HOME must be an absolute path")
		}
		return Store{filepath.Clean(root)}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, err
	}
	return Store{filepath.Join(home, ".codex-profiles")}, nil
}

func ValidateName(name string) error {
	if name == defaultProfile {
		return errors.New("default is reserved for your usual Codex setup")
	}
	if !profileName.MatchString(name) {
		return errors.New("use 1–48 lowercase letters, digits, hyphens, or underscores, starting with a letter or digit")
	}
	return nil
}

func (s Store) home(name string) string {
	return filepath.Join(s.root, "profiles", name)
}

func (s Store) List() ([]string, error) {
	names := []string{defaultProfile}
	entries, err := os.ReadDir(filepath.Join(s.root, "profiles"))
	if errors.Is(err, os.ErrNotExist) {
		return names, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() && ValidateName(entry.Name()) == nil {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func (s Store) lock(name string, mode int) (*os.File, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.root, "locks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	// Keep the lock file in place so every process locks the same inode.
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), mode|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("profile %q is in use", name)
		}
		return nil, err
	}
	return file, nil
}

func (s Store) require(name string) error {
	info, err := os.Lstat(s.home(name))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("profile %q does not exist", name)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("profile %q must be a directory", name)
	}
	return nil
}

func (s Store) Add(name string) error {
	lock, err := s.lock(name, syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer lock.Close()

	home := s.home(name)
	if _, err := os.Lstat(home); err == nil {
		return fmt.Errorf("profile %q already exists", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(home)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(parent, ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if err := os.WriteFile(filepath.Join(temp, "config.toml"), []byte("cli_auth_credentials_store = \"file\"\n"), 0600); err != nil {
		return err
	}
	if err := os.Rename(temp, home); err != nil {
		return err
	}
	// Once a shared chat pool exists, new profiles join it automatically.
	if _, err := os.Lstat(filepath.Join(s.root, "shared")); err == nil {
		linked, _, err := s.linkProfileChats(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cx: warning: could not share %s chats: %v\n", name, err)
		} else if len(linked) > 0 {
			fmt.Printf("Linked shared chats for %s.\n", name)
		}
	}
	return nil
}

func (s Store) Remove(name string) error {
	lock, err := s.lock(name, syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer lock.Close()

	if err := s.require(name); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(filepath.Dir(s.home(name)), ".deleted-")
	if err != nil {
		return err
	}
	if err := os.Rename(s.home(name), filepath.Join(temp, "profile")); err != nil {
		os.Remove(temp)
		return err
	}
	if err := os.RemoveAll(temp); err != nil {
		return fmt.Errorf("profile removed from the list, but cleanup of %q failed: %w", temp, err)
	}
	return nil
}
