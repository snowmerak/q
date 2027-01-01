package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/app/config"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
	"github.com/snowmerak/q/v3/pkg/task"
)

type packet map[string]any
type rpcInput struct {
	ID     json.RawMessage
	Method string
	Params struct {
		ProtocolVersion int
		Cwd, SessionID  string
		MCPServers      []json.RawMessage
		Prompt          []struct{ Type, Text string }
	}
	Result struct {
		Outcome struct{ Outcome, OptionID string }
	}
}
type acpOutput struct {
	mu     sync.Mutex
	out    io.Writer
	cancel context.CancelFunc
}

func (o *acpOutput) send(p packet) {
	o.mu.Lock()
	defer o.mu.Unlock()
	p["jsonrpc"] = "2.0"
	if json.NewEncoder(o.out).Encode(p) != nil {
		o.cancel()
	}
}
func (o *acpOutput) update(id, kind, text string) {
	o.send(packet{"method": "session/update", "params": packet{"sessionId": id, "update": packet{"sessionUpdate": kind, "content": packet{"type": "text", "text": text}}}})
}

// One interactive prompt owns the agent at a time. Keep reading cancellation
// notifications and permission responses while generation is in progress.
func serveACP(parent context.Context, in io.Reader, out io.Writer, loop *q3.Loop, cfg config.Config) error {
	ctx, stop := context.WithCancel(parent)
	defer stop()
	wire := &acpOutput{out: out, cancel: stop}
	input := make(chan rpcInput)
	end := make(chan error, 1)
	go func() {
		scan := bufio.NewScanner(in)
		scan.Buffer(nil, 4<<20)
		for scan.Scan() {
			var req rpcInput
			if json.Unmarshal(scan.Bytes(), &req) != nil {
				wire.send(packet{"id": nil, "error": packet{"code": -32700, "message": "invalid JSON"}})
				continue
			}
			select {
			case input <- req:
			case <-ctx.Done():
				return
			}
		}
		end <- scan.Err()
	}()
	sessions := map[string]*q3.Session{}
	var active string
	var cancel context.CancelFunc
	var done chan packet
	replies := make(chan rpcInput, 4)
	initialized := false
	defer func() {
		if done != nil {
			cancel()
			<-done
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-end:
			return err
		case response := <-done:
			wire.send(response)
			cancel()
			done = nil
			active = ""
		case req := <-input:
			id, p := req.ID, req.Params
			if req.Method == "" {
				if done != nil {
					select {
					case replies <- req:
					default:
					}
				}
				continue
			}
			if req.Method == "session/cancel" {
				if done != nil && p.SessionID == active {
					cancel()
				}
				continue
			}
			if len(id) == 0 {
				continue
			}
			ok := func(v any) { wire.send(packet{"id": id, "result": v}) }
			fail := func(code int, msg string) { wire.send(packet{"id": id, "error": packet{"code": code, "message": msg}}) }
			if done != nil {
				fail(-32000, "another prompt is active")
				continue
			}
			if !initialized && req.Method != "initialize" {
				fail(-32600, "initialize first")
				continue
			}
			switch req.Method {
			case "initialize":
				initialized = true
				ok(packet{"protocolVersion": 1, "agentInfo": packet{"name": "q3", "version": "3.0.0"}, "agentCapabilities": packet{"loadSession": true}})
			case "session/new", "session/load":
				if len(p.MCPServers) > 0 {
					fail(-32602, "configure MCP servers in Q3")
					continue
				}
				if !filepath.IsAbs(p.Cwd) {
					fail(-32602, "absolute cwd required")
					continue
				}
				project, err := q3.Project(p.Cwd)
				if err != nil || within(project, loop.Dir) || within(loop.Dir, project) {
					fail(-32602, "invalid project")
					continue
				}
				load := req.Method == "session/load"
				if load != (p.SessionID != "") {
					fail(-32602, "invalid session ID")
					continue
				}
				sess, err := loop.Agent.Session(p.SessionID, project)
				if err != nil || sess.Project != project {
					fail(-32602, "session unavailable")
					continue
				}
				if !load {
					if err = loop.State.Save(); err != nil {
						fail(-32603, err.Error())
						continue
					}
				}
				sessions[sess.ID] = sess
				if load {
					for _, m := range sess.History {
						if m.Content != "" {
							switch m.Role {
							case llm.RoleUser:
								wire.update(sess.ID, "user_message_chunk", m.Content)
							case llm.RoleAssistant:
								wire.update(sess.ID, "agent_message_chunk", m.Content)
							}
						}
					}
					ok(packet{})
				} else {
					ok(packet{"sessionId": sess.ID})
				}
			case "session/prompt":
				sess := sessions[p.SessionID]
				var parts []string
				for _, part := range p.Prompt {
					if part.Type != "text" {
						parts = nil
						break
					}
					parts = append(parts, part.Text)
				}
				text := strings.Join(parts, "\n")
				if sess == nil || strings.TrimSpace(text) == "" {
					fail(-32602, "open a session and supply a text prompt")
					continue
				}
				active = sess.ID
				run, finish := context.WithCancel(ctx)
				cancel = finish
				done = make(chan packet, 1)
				go func(finished chan<- packet) {
					defer finish()
					err := acpPrompt(run, wire, replies, loop, cfg, sess, text)
					response := packet{"id": id}
					switch {
					case run.Err() != nil:
						response["result"] = packet{"stopReason": "cancelled"}
					case err != nil:
						response["error"] = packet{"code": -32603, "message": err.Error()}
					default:
						response["result"] = packet{"stopReason": "end_turn"}
					}
					finished <- response
				}(done)
			default:
				fail(-32601, "method not found")
			}
		}
	}
}

func acpPrompt(ctx context.Context, wire *acpOutput, replies <-chan rpcInput, l *q3.Loop, cfg config.Config, s *q3.Session, text string) error {
	l.Session = s
	if text == "/cancel" {
		return l.Cancel()
	}
	if text == "/compact" {
		return l.Compact(ctx)
	}
	if report, ok := strings.CutPrefix(text, "/recover "); ok {
		if err := l.Recover(report); err != nil {
			return err
		}
		text = ""
	}
	if text == "/resume" {
		text = ""
	}
	if s.Pending && text != "" {
		return errors.New("use /resume or /cancel for the interrupted prompt")
	}
	commands := task.NewCommandManager(0)
	defer commands.Close()
	servers := task.NewMCPManagerForDataDir(l.Dir)
	defer servers.Close()
	servers.Configure(ctx, cfg.Tools.MCPServers)
	closeTools, err := l.AttachTools(ctx, cfg, commands, servers)
	if err != nil {
		return err
	}
	defer closeTools()
	l.Output = io.Discard
	previous := ""
	hasPlain := false
	l.Progress = func(phase, value string) {
		if phase == "plain" {
			hasPlain = true
		}
		if phase == "submitted" {
			if hasPlain {
				value = "\n\n---\n\n" + value
			}
			wire.update(s.ID, "agent_message_chunk", value)
			return
		}
		if phase == "generate" {
			previous = ""
		}
		if phase == "preview" && strings.HasPrefix(value, previous) {
			if diff := strings.TrimPrefix(value, previous); diff != "" {
				wire.update(s.ID, "agent_message_chunk", diff)
			}
			previous = value
		}
	}
	l.Approve = func(name, args string) (bool, error) {
		id := uuid.NewString()
		wire.send(packet{"id": id, "method": "session/request_permission", "params": packet{
			"sessionId": s.ID, "toolCall": packet{"toolCallId": id, "title": name + " " + args, "status": "pending"},
			"options": []packet{{"optionId": "yes", "kind": "allow_once", "name": "Allow once"}, {"optionId": "no", "kind": "reject_once", "name": "Reject"}}}})
		for {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case reply := <-replies:
				var rid string
				if json.Unmarshal(reply.ID, &rid) == nil && rid == id {
					return reply.Result.Outcome.Outcome == "selected" && reply.Result.Outcome.OptionID == "yes", nil
				}
			}
		}
	}
	l.Ask = func(string) (string, error) {
		return "", errors.New("ask the user directly in the response; wait for their next message")
	}
	if err := l.Turn(ctx, text); err != nil {
		return err
	}
	if l.Library != nil {
		_ = l.Library.SyncTurn(l.Meter(ctx), l.Agent)
	}
	return l.State.Save()
}

func runACP(ctx context.Context, in io.Reader, out, diag io.Writer, l *q3.Loop, cfg config.Config) error {
	if l.ACP || l.Model == "" {
		return errors.New("select a Q3 chat model for ACP server mode")
	}
	g, err := gateway.NewPartialContext(ctx, cfg.LLMGatewayConfig())
	if err != nil {
		return err
	}
	defer func() { _ = g.Close() }()
	l.Client = g
	l.ChatWindow = g.ContextLengths(ctx, l.Model)[l.Model]
	l.Library, err = q3.NewLibrary(ctx, l.Dir, cfg, diag)
	if err != nil {
		return err
	}
	defer l.Library.Close()
	return serveACP(ctx, in, out, l, cfg)
}
