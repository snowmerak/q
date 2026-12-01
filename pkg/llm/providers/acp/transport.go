package acp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type transport interface {
	ReadMessage() ([]byte, error)
	WriteMessage([]byte) error
	Close() error
}

type processTransport struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	reader *bufio.Scanner
	stderr *stderrTail
}

func startProcessTransport(cfg config) (transport, error) {
	cmd := exec.Command(cfg.command, cfg.args...)
	configureCommand(cmd)
	cmd.Dir = cfg.cwd
	// os/exec resolves duplicate keys in favor of the last entry, including
	// case-insensitive keys on Windows.
	cmd.Env = append(cmd.Environ(), cfg.environment...)
	cmd.WaitDelay = time.Second
	tail := &stderrTail{}
	cmd.Stderr = tail
	if cfg.stderr != nil {
		cmd.Stderr = io.MultiWriter(tail, cfg.stderr)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open agent stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("open agent stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, tail.describe(fmt.Errorf("start agent: %w", err))
	}
	reader := bufio.NewScanner(stdout)
	reader.Buffer(make([]byte, 64<<10), 16<<20)
	return &processTransport{cmd: cmd, stdin: stdin, stdout: stdout, reader: reader, stderr: tail}, nil
}

func (t *processTransport) ReadMessage() ([]byte, error) {
	if t.reader.Scan() {
		return bytes.Clone(t.reader.Bytes()), nil
	}
	if err := t.reader.Err(); err != nil {
		return nil, err
	}
	return nil, io.EOF
}

func (t *processTransport) WriteMessage(message []byte) error {
	_, err := t.stdin.Write(append(message, '\n'))
	return err
}

func (t *processTransport) Close() error {
	_ = t.stdin.Close()
	_ = t.cmd.Process.Kill()
	_ = t.stdout.Close()
	err := t.cmd.Wait()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil
	}
	return err
}

const stderrTailSize = 8 << 10

type stderrTail struct {
	mu   sync.Mutex
	data []byte
}

func (t *stderrTail) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case len(data) >= stderrTailSize:
		t.data = append(t.data[:0], data[len(data)-stderrTailSize:]...)
	default:
		if drop := len(t.data) + len(data) - stderrTailSize; drop > 0 {
			t.data = t.data[:copy(t.data, t.data[drop:])]
		}
		t.data = append(t.data, data...)
	}
	return len(data), nil
}

func (t *stderrTail) describe(err error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if tail := strings.TrimSpace(string(t.data)); tail != "" {
		return fmt.Errorf("%w (agent stderr: %s)", err, tail)
	}
	return err
}
