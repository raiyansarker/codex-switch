package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Chat history lives in the profile's CODEX_HOME like everything else, but
// unlike auth.json none of it is account-specific. Linking these items into
// one shared pool lets every profile record and resume the same chats.
var sharedChatDirs = []string{"sessions", "archived_sessions"}
var sharedChatFiles = []string{"session_index.jsonl", "session_index.jsonl.lock", "history.jsonl"}

const sharedPoolLock = "shared-pool"

func (s Store) sharedRoot() string {
	return filepath.Join(s.root, "shared")
}

func (s Store) RunShare(args []string) error {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return errors.New("usage: cx share [name...]")
		}
	}
	names := args
	if len(names) == 0 {
		var err error
		names, err = s.List()
		if err != nil {
			return err
		}
	} else {
		for _, name := range names {
			if name != defaultProfile {
				if err := s.require(name); err != nil {
					return err
				}
			}
		}
	}
	pool, err := s.lock(sharedPoolLock, syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer pool.Close()
	linked := 0
	for _, name := range names {
		items, already, err := s.shareProfile(name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		linked += len(items)
		if already {
			fmt.Printf("%s: already shared\n", name)
		} else {
			fmt.Printf("%s: linked %s\n", name, strings.Join(items, ", "))
		}
	}
	if linked > 0 {
		fmt.Println("Every profile now records chats in " + s.sharedRoot() + ".")
		fmt.Println("Resume any chat under any account with cx run <name> resume <session-id> (see cx chats).")
	}
	return nil
}

func (s Store) shareProfile(name string) ([]string, bool, error) {
	if name != defaultProfile {
		lock, err := s.lock(name, syscall.LOCK_EX)
		if err != nil {
			return nil, false, err
		}
		defer lock.Close()
	}
	return s.linkProfileChats(name)
}

// linkProfileChats converts the profile's chat storage into symlinks into the
// shared pool, merging any existing local data in first. Callers must hold the
// profile's exclusive lock (add() holds it for new profiles).
func (s Store) linkProfileChats(name string) ([]string, bool, error) {
	home := codexHomeFor(s, name)
	if home == "" {
		return nil, false, errors.New("could not locate the Codex home directory")
	}
	shared := s.sharedRoot()
	if err := os.MkdirAll(filepath.Join(shared, "sessions"), 0700); err != nil {
		return nil, false, err
	}
	retired := filepath.Join(shared, "retired", fmt.Sprintf("%s-%d", name, time.Now().UnixMilli()))
	var linked []string
	for _, item := range sharedChatDirs {
		done, err := s.linkChatItem(name, home, item, shared, retired, true)
		if err != nil {
			return linked, false, err
		}
		if done {
			linked = append(linked, item)
		}
	}
	for _, item := range sharedChatFiles {
		done, err := s.linkChatItem(name, home, item, shared, retired, false)
		if err != nil {
			return linked, false, err
		}
		if done {
			linked = append(linked, item)
		}
	}
	return linked, len(linked) == 0, nil
}

func (s Store) linkChatItem(name, home, item, shared, retired string, isDir bool) (bool, error) {
	local := filepath.Join(home, item)
	target := s.sharedTarget(name, item)
	sharedPath := filepath.Join(shared, item)
	info, err := os.Lstat(local)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		existing, err := os.Readlink(local)
		if err != nil {
			return false, err
		}
		if existing == target {
			return false, nil
		}
		if err := os.Remove(local); err != nil {
			return false, err
		}
		return true, os.Symlink(target, local)
	}
	if errors.Is(err, fs.ErrNotExist) {
		if isDir && item != "sessions" {
			if _, err := os.Lstat(sharedPath); errors.Is(err, fs.ErrNotExist) {
				return false, nil
			} else if err != nil {
				return false, err
			}
		}
		return true, os.Symlink(target, local)
	}
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(retired, 0700); err != nil {
		return false, err
	}
	if isDir {
		if err := mergeTree(local, sharedPath, retired); err != nil {
			return false, err
		}
		if err := os.Remove(local); err != nil {
			return false, err
		}
	} else {
		if err := mergeFile(local, sharedPath, retired); err != nil {
			return false, err
		}
	}
	return true, os.Symlink(target, local)
}

func (s Store) sharedTarget(name, item string) string {
	if name == defaultProfile {
		return filepath.Join(s.sharedRoot(), item)
	}
	// Relative to profiles/<name>/ so the store root can move.
	return filepath.Join("..", "..", "shared", item)
}

// mergeTree moves every entry of localDir into sharedDir, merging directory
// levels that already exist. Collisions are retired, never overwritten.
func mergeTree(localDir, sharedDir, retired string) error {
	entries, err := os.ReadDir(localDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		src := filepath.Join(localDir, entry.Name())
		dst := filepath.Join(sharedDir, entry.Name())
		switch {
		case entry.IsDir():
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
			if err := mergeTree(src, dst, retired); err != nil {
				return err
			}
			if err := os.Remove(src); err != nil {
				return err
			}
		case entry.Type()&os.ModeSymlink != 0:
			if err := retirePath(src, retired); err != nil {
				return err
			}
		default:
			if _, err := os.Lstat(dst); err == nil {
				if err := retirePath(src, retired); err != nil {
					return err
				}
			} else if errors.Is(err, fs.ErrNotExist) {
				if err := movePath(src, dst); err != nil {
					return err
				}
			} else {
				return err
			}
		}
	}
	return nil
}

// mergeFile merges line-oriented files (session index, prompt history). When
// the shared copy does not exist yet the local file simply becomes it.
func mergeFile(localPath, sharedPath, retired string) error {
	if _, err := os.Lstat(sharedPath); errors.Is(err, fs.ErrNotExist) {
		return movePath(localPath, sharedPath)
	} else if err != nil {
		return err
	}
	local, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}
	sharedData, err := os.ReadFile(sharedPath)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(sharedData), "\n") {
		seen[line] = true
	}
	var extra []string
	for _, line := range strings.Split(string(local), "\n") {
		if line != "" && !seen[line] {
			seen[line] = true
			extra = append(extra, line)
		}
	}
	if len(extra) > 0 {
		file, err := os.OpenFile(sharedPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		for _, line := range extra {
			fmt.Fprintln(file, line)
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	return retirePath(localPath, retired)
}

func retirePath(src, retired string) error {
	dst := filepath.Join(retired, filepath.Base(src))
	for i := 1; ; i++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		dst = fmt.Sprintf("%s.%d", filepath.Join(retired, filepath.Base(src)), i)
	}
	return movePath(src, dst)
}

// movePath renames src to dst, falling back to a copy when the paths cross
// filesystems.
func movePath(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	part := dst + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(part)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(part)
		return err
	}
	if err := os.Rename(part, dst); err != nil {
		os.Remove(part)
		return err
	}
	return os.Remove(src)
}

type chatEntry struct {
	ID        string
	Name      string
	UpdatedAt string
}

func (s Store) RunChats(args []string) error {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return errors.New("usage: cx chats [query]")
		}
	}
	output, err := chatsOutput(s, strings.ToLower(strings.Join(args, " ")))
	if err != nil {
		return err
	}
	fmt.Print(output)
	return nil
}

const chatListLimit = 30

func chatsOutput(s Store, query string) (string, error) {
	entries, err := sharedChats(s)
	if err != nil {
		return "", err
	}
	var matches []chatEntry
	for _, entry := range entries {
		if query == "" || strings.Contains(strings.ToLower(entry.Name), query) || strings.Contains(strings.ToLower(entry.ID), query) {
			matches = append(matches, entry)
		}
	}
	if len(matches) == 0 {
		if query != "" {
			return "", fmt.Errorf("no shared chats match %q", query)
		}
		return "No shared chats yet.\n", nil
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].UpdatedAt > matches[j].UpdatedAt
	})
	lines := make([]string, 0, chatListLimit+1)
	for i, entry := range matches {
		if i == chatListLimit {
			lines = append(lines, fmt.Sprintf("...and %d more; narrow the search", len(matches)-i))
			break
		}
		when := entry.UpdatedAt
		if len(when) >= 16 {
			when = strings.Replace(when[:16], "T", " ", 1)
		} else {
			when = "?"
		}
		name := entry.Name
		if name == "" {
			name = "(unnamed)"
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %s", when, entry.ID, name))
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// sharedChats lists sessions recorded in the shared pool, preferring the
// session index and falling back to rollout file names.
func sharedChats(s Store) ([]chatEntry, error) {
	index := filepath.Join(s.sharedRoot(), "session_index.jsonl")
	data, err := os.ReadFile(index)
	if errors.Is(err, fs.ErrNotExist) {
		return scanRolloutNames(filepath.Join(s.sharedRoot(), "sessions"))
	}
	if err != nil {
		return nil, err
	}
	type indexLine struct {
		ID        string `json:"id"`
		Name      string `json:"thread_name"`
		UpdatedAt string `json:"updated_at"`
	}
	latest := map[string]chatEntry{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		var parsed indexLine
		if err := json.Unmarshal([]byte(line), &parsed); err != nil || parsed.ID == "" {
			continue
		}
		entry := chatEntry{ID: parsed.ID, Name: parsed.Name, UpdatedAt: parsed.UpdatedAt}
		if old, ok := latest[parsed.ID]; !ok || entry.UpdatedAt >= old.UpdatedAt {
			latest[parsed.ID] = entry
		}
	}
	entries := make([]chatEntry, 0, len(latest))
	for _, entry := range latest {
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return scanRolloutNames(filepath.Join(s.sharedRoot(), "sessions"))
	}
	return entries, nil
}

func scanRolloutNames(dir string) ([]chatEntry, error) {
	var entries []chatEntry
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "rollout-") {
			return nil
		}
		base := strings.TrimSuffix(strings.TrimPrefix(name, "rollout-"), filepath.Ext(name))
		segments := strings.Split(base, "-")
		if len(segments) < 6 {
			return nil
		}
		id := strings.Join(segments[len(segments)-5:], "-")
		when := strings.Join(segments[:6], "-")
		entries = append(entries, chatEntry{ID: id, UpdatedAt: when})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}
