package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const DefaultWorkSession = "default"

const workSessionsDir = "work-sessions"

var workSessionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func validateWorkSessionID(id string) error {
	if !workSessionIDPattern.MatchString(id) {
		return errors.New("use 1–64 lowercase letters, digits, hyphens or underscores, starting with a letter or digit")
	}
	switch id {
	case "con", "prn", "aux", "nul":
		return fmt.Errorf("%q is a reserved name", id)
	}
	if len(id) == 4 && (strings.HasPrefix(id, "com") || strings.HasPrefix(id, "lpt")) && id[3] >= '0' && id[3] <= '9' {
		return fmt.Errorf("%q is a reserved name", id)
	}
	return nil
}

// WorkSessionDir resolves a session under an already resolved Q data root.
// The default session retains the root itself and can be initialized on first run.
func WorkSessionDir(root, id string) (string, error) {
	if id == "" || id == DefaultWorkSession {
		return root, nil
	}
	if err := validateWorkSessionID(id); err != nil {
		return "", err
	}
	parent := filepath.Join(root, workSessionsDir)
	if err := checkWorkSessionDir(parent); err != nil {
		return "", err
	}
	dir := filepath.Join(parent, id)
	if err := checkWorkSessionDir(dir); err != nil {
		return "", err
	}
	info, err := os.Lstat(filepath.Join(dir, FileName))
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("session %q must have a regular %s file", id, FileName)
	}
	return dir, nil
}

// ListWorkSessions returns the default session and all initialized named sessions.
func ListWorkSessions(root string) ([]string, error) {
	ids := []string{DefaultWorkSession}
	parent := filepath.Join(root, workSessionsDir)
	if err := checkWorkSessionDir(parent); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ids, nil
		}
		return nil, err
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || id == DefaultWorkSession || validateWorkSessionID(id) != nil {
			continue
		}
		if _, err := WorkSessionDir(root, id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// CreateWorkSession initializes a named session without starting its server.
// A blank listen address lets the OS choose an available loopback port when run.
func CreateWorkSession(root, id, listen string) error {
	if err := validateWorkSessionID(id); err != nil {
		return err
	}
	if id == DefaultWorkSession {
		return fmt.Errorf("session %q already exists: %w", id, os.ErrExist)
	}
	listen = strings.TrimSpace(listen)
	if listen == "" {
		listen = "127.0.0.1:0"
	}
	_, port, splitErr := net.SplitHostPort(listen)
	portNumber, portErr := strconv.Atoi(port)
	if splitErr != nil || portErr != nil || portNumber < 0 || portNumber > 65535 {
		return errors.New("enter an address with a port, such as 127.0.0.1:17072")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	parent := filepath.Join(root, workSessionsDir)
	if err := os.Mkdir(parent, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := checkWorkSessionDir(parent); err != nil {
		return err
	}
	dir := filepath.Join(parent, id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("session %q already exists: %w", id, os.ErrExist)
		}
		return err
	}
	cfg := Default()
	cfg.Server.Listen = listen
	if err := Save(filepath.Join(dir, FileName), cfg); err != nil {
		_ = os.Remove(dir)
		return err
	}
	return nil
}

func checkWorkSessionDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a directory inside the Q data root", path)
	}
	return nil
}
