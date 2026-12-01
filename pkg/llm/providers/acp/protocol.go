package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"time"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

type implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type initializeResult struct {
	ProtocolVersion int            `json:"protocolVersion"`
	AgentInfo       implementation `json:"agentInfo"`
	Capabilities    struct {
		Session struct {
			Close json.RawMessage `json:"close"`
		} `json:"sessionCapabilities"`
	} `json:"agentCapabilities"`
}

type configOption struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Category     string         `json:"category"`
	Type         string         `json:"type"`
	CurrentValue any            `json:"currentValue"`
	Options      []selectOption `json:"options"`
}

type selectOption struct {
	Value       string         `json:"value"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Group       string         `json:"group"`
	Options     []selectOption `json:"options"`
}

func (o configOption) current() string {
	current, _ := o.CurrentValue.(string)
	return current
}

func (o configOption) values() []string {
	var values []string
	for _, item := range o.Options {
		if item.Value != "" {
			values = append(values, item.Value)
		}
		for _, option := range item.Options {
			if option.Value != "" {
				values = append(values, option.Value)
			}
		}
	}
	return values
}

type sessionInfo struct {
	ID            string         `json:"sessionId"`
	ConfigOptions []configOption `json:"configOptions"`
	Models        *struct {
		Available []struct {
			ID          string `json:"modelId"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"availableModels"`
		Current string `json:"currentModelId"`
	} `json:"models"`
	Modes *struct {
		Available []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"availableModes"`
		Current string `json:"currentModeId"`
	} `json:"modes"`
}

func (s *sessionInfo) option(category string, aliases ...string) *configOption {
	for i := range s.ConfigOptions {
		option := &s.ConfigOptions[i]
		if option.Category == category && (option.Type == "" || option.Type == "select") {
			return option
		}
	}
	for i := range s.ConfigOptions {
		option := &s.ConfigOptions[i]
		if option.Type != "" && option.Type != "select" {
			continue
		}
		if option.ID == category {
			return option
		}
		for _, id := range aliases {
			if option.ID == id {
				return option
			}
		}
	}
	return nil
}

func (s *sessionInfo) effortOption() *configOption {
	return s.option("thought_level", "reasoning_effort", "effort", "thinking_level")
}

type promptResult struct {
	StopReason string          `json:"stopReason"`
	Usage      json.RawMessage `json:"usage"`
}

type sessionUpdate struct {
	Type          string          `json:"sessionUpdate"`
	AlternateType string          `json:"sessionUpdateType"`
	Content       json.RawMessage `json:"content"`
	Usage         json.RawMessage `json:"usage"`
	ToolCallID    string          `json:"toolCallId"`
	Title         string          `json:"title"`
	Status        string          `json:"status"`
	ModeID        string          `json:"currentModeId"`
	ConfigOptions []configOption  `json:"configOptions"`
}

func contentText(content json.RawMessage) string {
	var block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &block) == nil && (block.Type == "" || block.Type == "text") {
		return block.Text
	}
	var text string
	_ = json.Unmarshal(content, &text)
	return text
}

func readUsage(data json.RawMessage) *llmprovider.Usage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return nil
	}
	read := func(keys ...string) (int, bool) {
		for _, key := range keys {
			var value *int
			if raw, ok := fields[key]; ok && json.Unmarshal(raw, &value) == nil && value != nil {
				return *value, true
			}
		}
		return 0, false
	}
	input, hasInput := read("inputTokens", "input_tokens")
	output, hasOutput := read("outputTokens", "output_tokens")
	total, hasTotal := read("totalTokens", "total_tokens")
	cachedRead, hasRead := read("cachedReadTokens", "cached_read_tokens")
	cachedWrite, hasWrite := read("cachedWriteTokens", "cached_write_tokens")
	if !hasInput && !hasOutput && !hasTotal && !hasRead && !hasWrite {
		return nil
	}
	if !hasTotal {
		total = input + output
	}
	usage := &llmprovider.Usage{PromptTokens: input, CompletionTokens: output, TotalTokens: total}
	if hasRead || hasWrite {
		usage.PromptDetails = &llmprovider.TokenDetails{CachedTokens: cachedRead, CacheWriteTokens: cachedWrite}
	}
	return usage
}

type rpcMessage struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("JSON-RPC error %d: %s", e.Code, e.Message) }

type connection struct {
	transport transport
	writes    chan queuedWrite
	dead      chan struct{}
	stopOnce  sync.Once
	err       error // Published when dead is closed.
	closeErr  error

	ready   chan struct{}
	initErr error // Published when ready is closed.
	agent   initializeResult

	mu       sync.Mutex
	nextID   uint64
	pending  map[uint64]chan rpcMessage
	active   map[string]*chatStream
	idle     map[string]*session
	lastUsed uint64
}

type queuedWrite struct {
	data []byte
	done chan struct{}
}

func newConnection(transport transport) *connection {
	return &connection{
		transport: transport, writes: make(chan queuedWrite), dead: make(chan struct{}), ready: make(chan struct{}),
		pending: make(map[uint64]chan rpcMessage), active: make(map[string]*chatStream), idle: make(map[string]*session),
	}
}

func (c *connection) stop(err error) {
	c.stopOnce.Do(func() {
		c.closeErr = c.transport.Close()
		if process, ok := c.transport.(*processTransport); ok {
			err = process.stderr.describe(err)
		}
		c.err = err
		close(c.dead)
		c.mu.Lock()
		clear(c.idle)
		c.mu.Unlock()
	})
}

func (c *connection) writeLoop() {
	for {
		select {
		case <-c.dead:
			return
		case write := <-c.writes:
			if err := c.transport.WriteMessage(write.data); err != nil {
				c.stop(fmt.Errorf("write to agent: %w", err))
				return
			}
			close(write.done)
		}
	}
}

func (c *connection) send(ctx context.Context, message rpcMessage) (<-chan struct{}, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	message.Version = "2.0"
	data, err := json.Marshal(message)
	if err != nil {
		return nil, err
	}
	write := queuedWrite{data: data, done: make(chan struct{})}
	select {
	case c.writes <- write:
		return write.done, nil
	case <-c.dead:
		return nil, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *connection) readLoop() {
	for {
		data, err := c.transport.ReadMessage()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			c.stop(fmt.Errorf("read from agent: %w", err))
			return
		}
		if len(bytes.TrimSpace(data)) == 0 {
			continue
		}
		var message rpcMessage
		if err := json.Unmarshal(data, &message); err != nil {
			c.stop(fmt.Errorf("decode agent message: %w", err))
			return
		}
		hasID := len(message.ID) != 0 && !bytes.Equal(message.ID, []byte("null"))
		switch {
		case message.Method != "" && hasID:
			c.dispatchRequest(message)
		case message.Method == "session/update":
			c.dispatchUpdate(message.Params)
		case message.Method == "" && hasID:
			id, err := strconv.ParseUint(string(message.ID), 10, 64)
			if err != nil {
				continue
			}
			c.mu.Lock()
			if pending := c.pending[id]; pending != nil {
				delete(c.pending, id)
				pending <- message
			}
			c.mu.Unlock()
		}
	}
}

type pendingCall struct {
	id       uint64
	response chan rpcMessage
}

func (c *connection) startCall(ctx context.Context, method string, params any) (pendingCall, error) {
	data, err := json.Marshal(params)
	if err != nil {
		return pendingCall{}, err
	}
	c.mu.Lock()
	c.nextID++
	call := pendingCall{id: c.nextID, response: make(chan rpcMessage, 1)}
	c.pending[call.id] = call.response
	c.mu.Unlock()

	id := strconv.AppendUint(nil, call.id, 10)
	if _, err := c.send(ctx, rpcMessage{ID: id, Method: method, Params: data}); err != nil {
		c.forgetCall(call)
		return pendingCall{}, fmt.Errorf("%s: %w", method, err)
	}
	return call, nil
}

func (c *connection) forgetCall(call pendingCall) {
	c.mu.Lock()
	delete(c.pending, call.id)
	c.mu.Unlock()
}

func (c *connection) await(ctx context.Context, call pendingCall, result any) error {
	defer c.forgetCall(call)
	var message rpcMessage
	select {
	case message = <-call.response:
	case <-ctx.Done():
		select {
		case message = <-call.response:
		default:
			return ctx.Err()
		}
	case <-c.dead:
		// The agent may close stdout after sending its last response.
		select {
		case message = <-call.response:
		default:
			return c.err
		}
	}
	if message.Error != nil {
		return message.Error
	}
	if result != nil {
		return json.Unmarshal(message.Result, result)
	}
	return nil
}

func (c *connection) call(ctx context.Context, method string, params, result any) error {
	call, err := c.startCall(ctx, method, params)
	if err != nil {
		return err
	}
	if err := c.await(ctx, call, result); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}

const cleanupTimeout = 2 * time.Second

func (c *connection) closeSessions(ctx context.Context, sessionIDs ...string) {
	closeCapability := c.agent.Capabilities.Session.Close
	if len(closeCapability) == 0 || bytes.Equal(closeCapability, []byte("null")) || len(sessionIDs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()
	for _, id := range sessionIDs {
		if ctx.Err() != nil {
			return
		}
		_ = c.call(ctx, "session/close", map[string]string{"sessionId": id}, nil)
	}
}
