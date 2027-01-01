// Command q3 runs the Q3 CLI and local browser server.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/snowmerak/q/v3/internal/fsutil"
	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/internal/q3ui"
	cdp "github.com/snowmerak/q/v3/pkg/cdp/cli"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
	"github.com/snowmerak/q/v3/pkg/task"
)

const usage = `Q3 preview
  q3 serve
  q3 acp -agent ALIAS [-model PROVIDER/MODEL]
  q3 new ALIAS
  q3 rename -agent ALIAS NEW_ALIAS
  q3 agents | check
  q3 usage -agent ALIAS
  q3 sessions -agent ALIAS
  q3 learn -agent ALIAS
  q3 values -agent ALIAS [-project DIR]
  q3 chat -agent ALIAS [-idle 30s] [-project DIR | -session ID] [-model PROVIDER/MODEL] [MESSAGE]
  q3 index -agent ALIAS [-project DIR] [-kind knowledge|skill] FILE
  q3 search -agent ALIAS [-project DIR] [-kind archive|knowledge|skill] QUERY
  q3 sync -agent ALIAS [-all]
Use Q3_DATA_DIR to override ~/.q3. Chat commands: /resume /cancel /learn /values /usage /compact /recover /exit.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "cdp" {
		code := cdp.MainWithOptions(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr, cdp.Options{CommandPrefix: []string{"cdp"}})
		stop()
		os.Exit(code)
	}
	err := run(ctx, args, os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "q3:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out, diag io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		_, _ = fmt.Fprintln(out, usage)
		return nil
	}
	dir := os.Getenv("Q3_DATA_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(home, ".q3")
	}
	if args[0] == "serve" {
		server, err := q3ui.Open(ctx, dir, nil)
		if err != nil {
			return err
		}
		defer server.Close()
		_, _ = fmt.Fprintln(out, server.URL())
		return server.Wait()
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	dir, err := q3.Project(dir)
	if err != nil {
		return err
	}
	lock, err := fsutil.AcquireInstanceLock(filepath.Join(dir, "q3.lock"))
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	state, err := q3.Load(dir)
	if err != nil {
		return err
	}
	cmd := args[0]
	switch cmd {
	case "new":
		a, err := state.Create(strings.Join(args[1:], " "))
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, a.ID, a.Alias)
		return nil
	case "agents":
		for _, a := range state.Agents {
			_, _ = fmt.Fprintln(out, a.ID, a.Alias)
		}
		return nil
	case "check", "acp", "usage", "rename", "sessions", "chat", "learn", "values", "index", "search", "sync":
	default:
		return fmt.Errorf("unknown command %q, see q3 help", cmd)
	}
	cfg, err := q3.LoadConfig(dir)
	if err != nil {
		return err
	}
	if cmd == "check" {
		_, _ = fmt.Fprintf(out, "LLM providers: %d, Decisions providers: %d, embeddings enabled: %t (%s), search: %s\n", len(cfg.LLM.Providers), len(cfg.Decisions.Providers), cfg.Embeddings.Enabled, cfg.Embeddings.Model, q3.SearchSettings(cfg).Driver)
		return nil
	}
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(diag)
	idle := flags.Duration("idle", time.Duration(cfg.Q3.IdleSeconds)*time.Second, "interactive idle delay before reflection (0 disables)")
	agent := flags.String("agent", "", "alias or ID")
	project := flags.String("project", "", "project directory")
	sid := flags.String("session", "", "session ID")
	model := flags.String("model", "", "override the agent's chat model")
	kind := flags.String("kind", "knowledge", "archive, knowledge or skill")
	all := flags.Bool("all", false, "rebuild all documents for this agent")
	if err = flags.Parse(args[1:]); err != nil {
		return err
	}
	a := state.Lookup(*agent)
	if a == nil {
		return errors.New("select an existing -agent or create one with q3 new")
	}
	if cmd == "rename" {
		return state.Rename(a, strings.Join(flags.Args(), " "))
	}
	if cmd == "usage" {
		return json.NewEncoder(out).Encode(a.Usage)
	}
	if cmd == "sessions" {
		for _, s := range a.Sessions {
			_, _ = fmt.Fprintf(out, "%s  %s  pending=%t  messages=%d\n", s.ID, s.Project, s.Pending, len(s.History))
		}
		return nil
	}
	path, err := q3.Project(*project)
	if err != nil {
		return err
	}
	if *sid != "" && cmd != "chat" {
		return errors.New("-session is only valid with chat")
	}
	if cmd == "values" {
		return json.NewEncoder(out).Encode(a.CurrentValues(q3.Scope(path)))
	}
	if *idle < 0 {
		return errors.New("-idle must be nonnegative")
	}
	loop := &q3.Loop{State: state, Agent: a, Dir: dir, Output: out}
	loop.ConfigureModels(cfg, *model)
	if cmd == "acp" {
		return runACP(ctx, in, out, diag, loop, cfg)
	}
	if cmd == "chat" || cmd == "learn" {
		if cmd == "learn" {
			if path != "" {
				return errors.New("learn processes all pending sessions for the chosen agent; omit -project")
			}
			if !a.Idle() {
				return errors.New("finish or cancel the pending turn before reflection")
			}
			if !a.NeedsReview() {
				_, _ = fmt.Fprintln(out, "nothing to review")
				return nil
			}
		}
		g, err := gateway.NewPartialContext(ctx, cfg.LLMGatewayConfig())
		if err != nil {
			return err
		}
		defer func() { _ = g.Close() }()
		loop.Client = g
		if m, err := g.Model(ctx, loop.Model); err == nil {
			loop.ChatWindow = int(m.ContextLength)
		}
		if m, err := g.Model(ctx, loop.ReviewModel); err == nil {
			loop.ReviewWindow = int(m.ContextLength)
		}
		if cmd == "learn" {
			return reviewNow(ctx, loop, out)
		}
	}
	lib, err := q3.NewLibrary(ctx, dir, cfg, diag)
	if err != nil {
		if cmd != "chat" {
			return err
		}
		_, _ = fmt.Fprintln(diag, "search offline:", err)
	}
	defer lib.Close()
	ctx = loop.Meter(ctx)
	input := strings.Join(flags.Args(), " ")
	switch cmd {
	case "index":
		if *kind != "knowledge" && *kind != "skill" {
			return errors.New("index accepts knowledge or skill")
		}
		if flags.NArg() != 1 {
			return errors.New("specify one UTF-8 file")
		}
		file, err := filepath.Abs(input)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) || strings.TrimSpace(string(b)) == "" {
			return errors.New("expected non-empty UTF-8 text")
		}
		if lib == nil {
			return errors.New("configure search before indexing")
		}
		count := a.Add(*kind, q3.Scope(path), file, string(b))
		if err = state.Save(); err != nil {
			return err
		}
		if err = lib.Sync(ctx, a, false); err != nil {
			return err
		}
		if err = state.Save(); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "indexed chunks:", count)
		return nil
	case "sync":
		if err = lib.Sync(ctx, a, *all); err != nil {
			return err
		}
		return state.Save()
	case "search":
		docs, err := lib.Find(ctx, a, q3.Scope(path), *kind, input, 0)
		if err != nil {
			return err
		}
		for i := range docs {
			docs[i].Indexed = ""
		}
		if err = state.Save(); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(docs)
	}
	if loop.Model == "" {
		return errors.New("choose -model or configure llm.roles.chat_model")
	}
	session, err := a.Session(*sid, path)
	if err != nil {
		return err
	}
	if session.Project != "" {
		if within(session.Project, dir) || within(dir, session.Project) {
			return errors.New("project and Q3 data directory must be separate")
		}
	}

	commands := task.NewCommandManager(2 * time.Minute)
	defer commands.Close()
	mcp := task.NewMCPManagerForDataDir(dir)
	defer mcp.Close()
	for _, server := range mcp.Configure(ctx, cfg.Tools.MCPServers) {
		if server.Error != "" {
			_, _ = fmt.Fprintln(diag, "MCP", server.ID, server.Error)
		}
	}
	loop.Session = session
	ctx = loop.Meter(ctx)
	closeTools, err := loop.AttachTools(ctx, cfg, commands, mcp)
	if err != nil {
		return err
	}
	defer closeTools()
	reader := bufio.NewScanner(in)
	reader.Buffer(make([]byte, 4096), 1<<20)
	ask := func(prompt string) (string, error) {
		if _, err := fmt.Fprint(diag, prompt, " "); err != nil {
			return "", err
		}
		if !reader.Scan() {
			return "", io.EOF
		}
		return reader.Text(), nil
	}
	loop.Library, loop.Ask = lib, ask
	loop.ACPApprove = func(wait context.Context, details string) bool {
		if wait.Err() != nil {
			return false
		}
		answer, e := ask(fmt.Sprintf("Allow ACP action once %q? [y/N]", details))
		return e == nil && strings.EqualFold(strings.TrimSpace(answer), "y")
	}
	_, _ = fmt.Fprintln(diag, "session", session.ID)
	once := strings.TrimSpace(input) != ""
	for {
		if !once {
			if session.Pending {
				_, _ = fmt.Fprintln(diag, "Unfinished turn. /resume or /cancel")
			}
			input, err = idlePrompt(ctx, loop, *idle, ask, diag)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
		switch strings.TrimSpace(input) {
		case "/exit":
			return nil
		case "/learn":
			err = reviewNow(ctx, loop, out)
			if once {
				return err
			}
			if err != nil {
				_, _ = fmt.Fprintln(diag, err)
			}
			continue
		case "/usage":
			err = json.NewEncoder(out).Encode([]any{session.Window, session.Usage})
			if once || err != nil {
				return err
			}
			continue
		case "/values":
			err = json.NewEncoder(out).Encode(a.CurrentValues(q3.Scope(session.Project)))
			if once || err != nil {
				return err
			}
			continue
		case "/compact":
			err = loop.Compact(ctx)
			if err == nil {
				_, _ = fmt.Fprintln(out, "compacted through", session.Digest.Through)
			}
		case "/recover":
			var report string
			report, err = ask("Describe verified effects of the interrupted tool:")
			if err == nil {
				err = loop.Recover(report)
			}
			if err == nil {
				err = loop.Turn(ctx, "")
			}
		case "/cancel":
			err = loop.Cancel()
		case "/resume":
			err = loop.Turn(ctx, "")
		case "":
			continue
		default:
			err = loop.Turn(ctx, input)
		}
		if err != nil {
			return err
		}
		if lib != nil {
			if err = lib.SyncTurn(loop.Meter(ctx), a); err != nil {
				_, _ = fmt.Fprintln(diag, "index pending:", err)
			} else if err = state.Save(); err != nil {
				return err
			}
		}
		if once {
			return nil
		}
	}
}
func reviewNow(ctx context.Context, loop *q3.Loop, out io.Writer) error {
	start := len(loop.Agent.Learning.History)
	err := loop.Reflect(ctx, "explicit")
	for _, r := range loop.Agent.Learning.History[start:] {
		_, _ = fmt.Fprintf(out, "review %s %s calls=%d tokens=%d/%d\n", r.ID, r.Status, r.Calls, r.InputTokens, r.OutputTokens)
	}
	if err == nil && len(loop.Agent.Learning.History) == start {
		_, _ = fmt.Fprintln(out, "nothing to review")
	}
	return err
}

// The scanner stays on the foreground goroutine. The worker owns the state
// until cancellation and join, including when the scanner reaches EOF.
func idlePrompt(ctx context.Context, loop *q3.Loop, delay time.Duration, ask func(string) (string, error), diag io.Writer) (string, error) {
	if delay == 0 || !loop.Agent.NeedsReview() {
		return ask(">")
	}
	idle, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-idle.Done():
			done <- nil
		case <-timer.C:
			done <- loop.Reflect(idle, "idle")
		}
	}()
	input, err := ask(">")
	cancel()
	if reviewErr := <-done; reviewErr != nil && !errors.Is(reviewErr, context.Canceled) {
		_, _ = fmt.Fprintln(diag, "review pending:", reviewErr)
	}
	return input, err
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}
