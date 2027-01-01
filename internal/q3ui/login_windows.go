package q3ui

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const loginValue = "Snowmerak.Q3"

type windowsLogin struct {
	key, command string
}

func newLoginStartup() loginStartup {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return windowsLogin{`Software\Microsoft\Windows\CurrentVersion\Run`, `"` + exe + `" --start-hidden`}
}

func (l windowsLogin) read() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, l.key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer k.Close()
	value, _, err := k.GetStringValue(loginValue)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return value, err
}

func (l windowsLogin) enabled() (bool, error) {
	value, err := l.read()
	return strings.EqualFold(value, l.command), err
}

func (l windowsLogin) write(value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, l.key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if value != "" {
		return k.SetStringValue(loginValue, value)
	}
	err = k.DeleteValue(loginValue)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func (l windowsLogin) set(enabled bool) (func() error, error) {
	previous, err := l.read()
	if err != nil || enabled == strings.EqualFold(previous, l.command) {
		// In particular, never unregister another installation on disable.
		return nil, err
	}
	next := ""
	if enabled {
		next = l.command
	}
	if err := l.write(next); err != nil {
		return nil, err
	}
	return func() error { return l.write(previous) }, nil
}
