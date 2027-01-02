// Package acp connects to Agent Client Protocol v1 agents over stdio.
package acp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
)

const maxCachedSessions = 64

var errProviderClosed = errors.New("acp: provider closed")

type Provider struct {
	config config

	mu     sync.Mutex
	conn   *connection
	closed bool
}

var (
	_ llmprovider.Provider    = (*Provider)(nil)
	_ llmprovider.ModelLister = (*Provider)(nil)
)

func New(options ...Option) *Provider {
	p := &Provider{config: config{
		initTimeout: 15 * time.Second,
		clientInfo:  implementation{Name: "q", Version: "3.0.0"},
	}}
	for _, option := range options {
		option(p)
	}
	return p
}

func (p *Provider) ensureStarted(ctx context.Context) (*connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conn, err := p.getConnection()
	if err != nil {
		return nil, err
	}
	select {
	case <-conn.ready:
		return conn, conn.initErr
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *Provider) getConnection() (*connection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errProviderClosed
	}
	if p.conn != nil {
		select {
		case <-p.conn.dead:
		default:
			return p.conn, nil
		}
	}

	factory := p.config.transportFactory
	if factory == nil {
		factory = func() (transport, error) { return startProcessTransport(p.config) }
	}
	transport, err := factory()
	if err != nil {
		return nil, fmt.Errorf("acp: %w", err)
	}
	conn := newConnection(transport)
	p.conn = conn
	go conn.writeLoop()
	go conn.readLoop()
	go p.initialize(conn)
	return conn, nil
}

func (p *Provider) initialize(conn *connection) {
	defer close(conn.ready)
	ctx, cancel := context.WithTimeout(context.Background(), p.config.initTimeout)
	defer cancel()
	params := map[string]any{
		"protocolVersion": 1,
		"clientInfo":      p.config.clientInfo,
		"clientCapabilities": map[string]any{
			"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false,
		},
	}
	err := conn.call(ctx, "initialize", params, &conn.agent)
	if err == nil && conn.agent.ProtocolVersion != 1 {
		err = fmt.Errorf("initialize: unsupported agent protocol version %d", conn.agent.ProtocolVersion)
	}
	if err != nil {
		conn.stop(err)
		conn.initErr = fmt.Errorf("acp: %w", conn.err)
	}
}

func (p *Provider) Close() error {
	p.mu.Lock()
	p.closed = true
	conn := p.conn
	p.mu.Unlock()
	if conn != nil {
		conn.stop(errProviderClosed)
		return conn.closeErr
	}
	return nil
}

type session struct {
	sessionInfo
	cwd      string
	convID   string
	sent     []llmprovider.Message
	reply    string
	lastUsed uint64
}

func (c *connection) newSession(ctx context.Context, cwd string) (*session, error) {
	params := struct {
		CWD        string   `json:"cwd"`
		MCPServers []string `json:"mcpServers"`
	}{CWD: cwd, MCPServers: []string{}}
	s := &session{cwd: cwd}
	if err := c.call(ctx, "session/new", params, &s.sessionInfo); err != nil {
		return nil, err
	}
	if s.ID == "" {
		return nil, errors.New("session/new: agent returned no session ID")
	}
	return s, nil
}

func (p *Provider) ListModels(ctx context.Context) ([]llmprovider.Model, error) {
	conn, err := p.ensureStarted(ctx)
	if err != nil {
		return nil, err
	}
	s, err := conn.newSession(ctx, firstNonEmpty(p.config.cwd, os.TempDir()))
	if err != nil {
		return nil, err
	}
	defer conn.closeSessions(context.WithoutCancel(ctx), s.ID)

	modelIDs := legacyModelIDs(&s.sessionInfo)
	modelOption := s.option("model")
	if modelOption != nil {
		if ids := modelOption.values(); len(ids) > 0 {
			modelIDs = ids
		}
	}
	if len(modelIDs) == 0 {
		modelIDs = []string{firstNonEmpty(p.config.model, "default")}
	}
	var modes []string
	var defaultMode string
	if option := s.option("mode"); option != nil {
		modes, defaultMode = option.values(), option.current()
	}
	if len(modes) == 0 && s.Modes != nil {
		defaultMode = s.Modes.Current
		for _, mode := range s.Modes.Available {
			modes = append(modes, mode.ID)
		}
	}
	reasoning := modelReasoning(&s.sessionInfo, modelIDs, modelOption != nil)
	models := make([]llmprovider.Model, 0, len(modelIDs))
	for _, id := range modelIDs {
		toolCalling := false
		models = append(models, llmprovider.Model{
			ID: id, Object: "model",
			Capabilities: &llmprovider.ModelCapabilities{
				ToolCalling: &toolCalling, Reasoning: reasoning[id],
				ACP: &llmprovider.ACPCapabilities{
					AvailableModes: slices.Clone(modes), DefaultMode: defaultMode,
					AgentName: conn.agent.AgentInfo.Name, AgentVersion: conn.agent.AgentInfo.Version,
				},
			},
		})
	}
	return models, nil
}

func legacyModelIDs(s *sessionInfo) []string {
	if s.Models == nil {
		return nil
	}
	ids := make([]string, 0, len(s.Models.Available))
	for _, model := range s.Models.Available {
		ids = append(ids, model.ID)
	}
	return ids
}

func modelReasoning(s *sessionInfo, ids []string, hasModelOption bool) map[string]*llmprovider.ReasoningCapabilities {
	option := s.effortOption()
	if option == nil {
		return nil
	}
	efforts := option.values()
	capabilities := func(values []string) *llmprovider.ReasoningCapabilities {
		result := &llmprovider.ReasoningCapabilities{
			Supported: true, Control: llmprovider.ReasoningControlEffort, SupportedEfforts: slices.Clone(values),
		}
		if slices.Contains(values, option.current()) {
			result.DefaultEffort = option.current()
		}
		return result
	}
	byModel := make(map[string]*llmprovider.ReasoningCapabilities)
	if hasModelOption && s.Models != nil {
		variants := make(map[string]bool, len(s.Models.Available))
		for _, model := range s.Models.Available {
			variants[model.ID] = true
		}
		for _, id := range ids {
			var matched []string
			for _, effort := range efforts {
				if variants[id+"-"+effort] {
					matched = append(matched, effort)
				}
			}
			if len(matched) != 0 {
				byModel[id] = capabilities(matched)
			}
		}
	}
	if len(byModel) == 0 && len(efforts) != 0 {
		for _, id := range ids {
			byModel[id] = capabilities(efforts)
		}
	}
	return byModel
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (p *Provider) Chat(ctx context.Context, req llmprovider.ChatRequest) (*llmprovider.ChatResponse, error) {
	stream, err := p.ChatStream(ctx, req)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	response := &llmprovider.ChatResponse{
		Object:  "chat.completion",
		Choices: []llmprovider.Choice{{Message: llmprovider.Message{Role: llmprovider.RoleAssistant}}},
	}
	var content, reasoning strings.Builder
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		response.ID, response.Created, response.Model = chunk.ID, chunk.Created, chunk.Model
		response.ConversationID = chunk.ConversationID
		if len(chunk.Choices) != 0 {
			choice := chunk.Choices[0]
			if choice.Delta != nil {
				content.WriteString(choice.Delta.Content)
				reasoning.WriteString(choice.Delta.Reasoning)
			}
			response.Choices[0].FinishReason = choice.FinishReason
		}
		if chunk.Usage != nil {
			response.Usage.Merge(*chunk.Usage)
		}
	}
	response.Choices[0].Message.Content = content.String()
	response.Choices[0].Message.Reasoning = reasoning.String()
	return response, nil
}

func (p *Provider) ChatStream(ctx context.Context, req llmprovider.ChatRequest) (llmprovider.Stream, error) {
	for _, msg := range req.Messages {
		for _, part := range msg.ContentParts {
			switch part["type"] {
			case "input_audio", "video_url", "image_url", "input_image":
				return nil, errors.New("ACP 연결에서는 첨부파일을 보낼 수 없습니다")
			}
		}
	}
	conn, err := p.ensureStarted(ctx)
	if err != nil {
		return nil, err
	}
	cwd := firstNonEmpty(req.WorkingDirectory, p.config.cwd, os.TempDir())
	model := firstNonEmpty(req.Model, p.config.model)
	mode := firstNonEmpty(req.ACPMode, p.config.mode)
	policy := "reject"
	switch p.config.permissionPolicy {
	case "allow", "reject":
		policy = p.config.permissionPolicy
	default:
		switch req.ACPPermissionPolicy {
		case "bypass", "auto-detection", "request":
			policy = req.ACPPermissionPolicy
		}
	}

	// ACP sends text only. Keep the same text and roles for prefix matching,
	// independent of provider-specific fields or caller mutations.
	history := make([]llmprovider.Message, len(req.Messages))
	for i, message := range req.Messages {
		history[i] = llmprovider.Message{Role: message.Role, Content: message.TextContent()}
	}
	s, stale := conn.takeSession(cwd, req.ConversationID, history)
	conn.closeSessions(ctx, stale...)
	fresh := s == nil
	if fresh {
		s, err = conn.newSession(ctx, cwd)
		if err != nil {
			return nil, err
		}
	}
	s.convID = firstNonEmpty(req.ConversationID, s.convID)
	if err := conn.configureSession(ctx, s, model, req.ReasoningEffort, mode); err != nil {
		conn.closeSessions(context.WithoutCancel(ctx), s.ID)
		return nil, err
	}

	text := formatPrompt(s.unsent(history), fresh)
	params := map[string]any{
		"sessionId": s.ID,
		"prompt":    []map[string]string{{"type": "text", "text": text}},
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream := &chatStream{
		ctx: streamCtx, cancel: cancel, sessionID: s.ID, model: firstNonEmpty(model, s.currentModel(), "default"),
		id: "acp-" + rand.Text(), policy: policy, approve: req.ACPApprove, created: time.Now().Unix(),
		ready: make(chan struct{}, 1), done: make(chan struct{}),
		tools: make(map[string]toolActivity),
	}
	conn.mu.Lock()
	conn.active[s.ID] = stream
	conn.mu.Unlock()
	call, err := conn.startCall(streamCtx, "session/prompt", params)
	if err != nil {
		cancel()
		conn.releaseSession(s, false)
		conn.closeSessions(context.WithoutCancel(ctx), s.ID)
		return nil, err
	}
	go conn.runPrompt(stream, call, s, history)
	return stream, nil
}

func (s *session) currentModel() string {
	if option := s.option("model"); option != nil {
		return option.current()
	}
	if s.Models != nil {
		return s.Models.Current
	}
	return ""
}

func (c *connection) configureSession(ctx context.Context, s *session, model, effort, mode string) error {
	if model != "" {
		if option := s.option("model"); option != nil {
			if err := c.setOption(ctx, s, option, model); err != nil {
				return err
			}
		} else if s.Models != nil && s.Models.Current != model {
			if err := c.call(ctx, "session/set_model", map[string]string{"sessionId": s.ID, "modelId": model}, nil); err != nil {
				return err
			}
			s.Models.Current = model
		}
	}
	if option := s.effortOption(); option != nil && effort != "" {
		if err := c.setOption(ctx, s, option, effort); err != nil {
			return err
		}
	}
	if mode != "" {
		if option := s.option("mode"); option != nil {
			return c.setOption(ctx, s, option, mode)
		}
		if s.Modes != nil && s.Modes.Current != mode {
			if err := c.call(ctx, "session/set_mode", map[string]string{"sessionId": s.ID, "modeId": mode}, nil); err != nil {
				return err
			}
			s.Modes.Current = mode
		}
	}
	return nil
}

func (c *connection) setOption(ctx context.Context, s *session, option *configOption, value string) error {
	if option.current() == value {
		return nil
	}
	var result struct {
		ConfigOptions []configOption `json:"configOptions"`
	}
	params := map[string]string{"sessionId": s.ID, "configId": option.ID, "value": value}
	if err := c.call(ctx, "session/set_config_option", params, &result); err != nil {
		return err
	}
	if result.ConfigOptions != nil {
		s.ConfigOptions = result.ConfigOptions
	} else {
		option.CurrentValue = value
	}
	return nil
}

// unsent assumes the saved history is a prefix. The agent also knows its
// previous reply, which some clients echo back before the next user turn.
func (s *session) unsent(history []llmprovider.Message) []llmprovider.Message {
	remaining := history[len(s.sent):]
	if len(remaining) > 0 && s.reply != "" && remaining[0].Role == llmprovider.RoleAssistant && remaining[0].Content == s.reply {
		remaining = remaining[1:]
	}
	return remaining
}

func (c *connection) takeSession(cwd, convID string, messages []llmprovider.Message) (*session, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var best *session
	var bestMatchesID bool
	var stale []string
	for _, s := range c.idle {
		if s.cwd != cwd || (s.convID != convID && (convID != "" || strings.HasPrefix(s.convID, "q3:"))) {
			continue
		}
		matchesID := convID != "" && s.convID == convID
		prefix := isMessagePrefix(s.sent, messages)
		// Replaying identical history needs a fresh session, otherwise the
		// incremental prompt would be empty.
		if !prefix || len(s.unsent(messages)) == 0 {
			if matchesID || (prefix && convID == "" && s.convID == "") {
				delete(c.idle, s.ID)
				stale = append(stale, s.ID)
			}
			continue
		}
		if !matchesID && len(s.sent) == 0 {
			continue
		}
		if best == nil || matchesID && !bestMatchesID || matchesID == bestMatchesID &&
			(len(s.sent) > len(best.sent) || len(s.sent) == len(best.sent) && s.lastUsed > best.lastUsed) {
			best, bestMatchesID = s, matchesID
		}
	}
	if best != nil {
		delete(c.idle, best.ID)
	}
	return best, stale
}

func isMessagePrefix(prefix, messages []llmprovider.Message) bool {
	if len(prefix) > len(messages) {
		return false
	}
	for i, message := range prefix {
		if message.Role != messages[i].Role || message.Content != messages[i].Content {
			return false
		}
	}
	return true
}

func formatPrompt(messages []llmprovider.Message, fresh bool) string {
	if len(messages) == 1 && messages[0].Role == llmprovider.RoleUser {
		return messages[0].Content
	}
	var prompt strings.Builder
	for i, message := range messages {
		if i > 0 {
			prompt.WriteString("\n\n")
		}
		switch message.Role {
		case llmprovider.RoleSystem, llmprovider.RoleDeveloper:
			prompt.WriteString("[System Instructions]\n")
		case llmprovider.RoleUser:
			if fresh || i != len(messages)-1 {
				prompt.WriteString("[User]\n")
			}
		case llmprovider.RoleAssistant:
			prompt.WriteString("[Assistant]\n")
		case llmprovider.RoleTool:
			prompt.WriteString("[Tool]\n")
		}
		prompt.WriteString(message.Content)
	}
	return prompt.String()
}

func (c *connection) releaseSession(s *session, keep bool) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.active, s.ID)
	select {
	case <-c.dead:
		return ""
	default:
	}
	if !keep {
		return s.ID
	}
	c.lastUsed++
	s.lastUsed = c.lastUsed
	c.idle[s.ID] = s
	if len(c.idle) <= maxCachedSessions {
		return ""
	}
	var oldest *session
	for _, s := range c.idle {
		if oldest == nil || s.lastUsed < oldest.lastUsed {
			oldest = s
		}
	}
	delete(c.idle, oldest.ID)
	return oldest.ID
}

type chatStream struct {
	ctx          context.Context
	cancel       context.CancelFunc
	id           string
	sessionID    string
	model        string
	policy       string
	approve      func(context.Context, string) bool
	permissionMu sync.Mutex
	created      int64
	ready        chan struct{}
	done         chan struct{}

	mu            sync.Mutex
	queue         []*llmprovider.ChatChunk
	finished      bool
	err           error
	reply         strings.Builder
	configOptions []configOption
	modeID        string
	tools         map[string]toolActivity
}

type toolActivity struct {
	title  string
	status string
}

func (s *chatStream) Recv() (*llmprovider.ChatChunk, error) {
	for {
		s.mu.Lock()
		if len(s.queue) != 0 {
			chunk := s.queue[0]
			s.queue[0] = nil
			s.queue = s.queue[1:]
			s.mu.Unlock()
			return chunk, nil
		}
		finished, err := s.finished, s.err
		s.mu.Unlock()
		if finished {
			if err != nil {
				return nil, err
			}
			return nil, io.EOF
		}
		select {
		case <-s.ready:
		case <-s.done:
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		}
	}
}

func (s *chatStream) Close() error {
	select {
	case <-s.done:
	default:
		s.cancel()
		<-s.done
	}
	return nil
}

func (s *chatStream) enqueue(delta *llmprovider.Message, finish string, usage *llmprovider.Usage) {
	chunk := &llmprovider.ChatChunk{
		ID: s.id, Object: "chat.completion.chunk", Created: s.created,
		Model: s.model, ConversationID: s.sessionID, Usage: usage,
	}
	if delta != nil || finish != "" {
		chunk.Choices = []llmprovider.Choice{{Delta: delta, FinishReason: finish}}
	}
	s.queue = append(s.queue, chunk)
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (c *connection) runPrompt(stream *chatStream, call pendingCall, s *session, history []llmprovider.Message) {
	var result promptResult
	err := c.await(stream.ctx, call, &result)
	if err != nil && errors.Is(err, stream.ctx.Err()) {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		params, _ := json.Marshal(map[string]string{"sessionId": s.ID})
		written, sendErr := c.send(ctx, rpcMessage{Method: "session/cancel", Params: params})
		if sendErr == nil {
			select {
			case <-written:
			case <-c.dead:
			case <-ctx.Done():
				sendErr = ctx.Err()
			}
		}
		cancel()
		if errors.Is(sendErr, context.DeadlineExceeded) {
			c.stop(fmt.Errorf("session/cancel: %w", sendErr))
		}
	}

	stream.mu.Lock()
	keep := err == nil && result.StopReason != "cancelled"
	if keep {
		s.sent, s.reply = history, stream.reply.String()
		if stream.configOptions != nil {
			s.ConfigOptions = stream.configOptions
		}
		if stream.modeID != "" && s.Modes != nil {
			s.Modes.Current = stream.modeID
		}
	}
	closeID := c.releaseSession(s, keep)
	if err == nil {
		stream.enqueue(&llmprovider.Message{}, finishReason(result.StopReason), readUsage(result.Usage))
	} else {
		stream.err = fmt.Errorf("session/prompt: %w", err)
	}
	stream.finished = true
	stream.mu.Unlock()
	close(stream.done)
	stream.cancel()
	if closeID != "" {
		c.closeSessions(context.Background(), closeID)
	}
}

func finishReason(reason string) string {
	switch reason {
	case "max_tokens", "max_turn_requests":
		return "length"
	case "refusal":
		return "content_filter"
	case "cancelled":
		return "cancelled"
	default:
		return "stop"
	}
}

func (c *connection) activeStream(sid string) *chatStream {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active[sid]
}

func (c *connection) dispatchUpdate(raw json.RawMessage) {
	var params struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return
	}
	stream := c.activeStream(params.SessionID)
	if stream == nil {
		return
	}
	var update sessionUpdate
	if err := json.Unmarshal(params.Update, &update); err != nil {
		return
	}
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if stream.finished || stream.ctx.Err() != nil {
		return
	}

	switch firstNonEmpty(update.Type, update.AlternateType) {
	case "agent_message_chunk":
		if text := contentText(update.Content); text != "" {
			stream.reply.WriteString(text)
			stream.enqueue(&llmprovider.Message{Role: llmprovider.RoleAssistant, Content: text}, "", nil)
		}
	case "agent_thought_chunk":
		if text := contentText(update.Content); text != "" {
			stream.enqueue(&llmprovider.Message{Reasoning: text}, "", nil)
		}
	case "tool_call", "tool_call_update":
		stream.reportTool(update.ToolCallID, update.Title, update.Status)
	case "usage_update":
		usage := readUsage(update.Usage)
		if usage == nil {
			usage = readUsage(params.Update)
		}
		if usage != nil {
			stream.enqueue(nil, "", usage)
		}
	case "config_option_update":
		stream.configOptions = update.ConfigOptions
	case "current_mode_update":
		stream.modeID = update.ModeID
	}
}

func singleLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func (s *chatStream) reportTool(id, title, status string) {
	key := firstNonEmpty(id, title)
	last, seen := s.tools[key]
	activity := toolActivity{
		title:  firstNonEmpty(singleLine(title), last.title, "tool"),
		status: firstNonEmpty(singleLine(status), last.status),
	}
	if seen && activity == last {
		return
	}
	s.tools[key] = activity
	line := "[ACP Tool: " + activity.title
	if activity.status != "" {
		line += " (" + activity.status + ")"
	}
	s.enqueue(&llmprovider.Message{Reasoning: line + "]\n"}, "", nil)
}

type permissionRequest struct {
	SessionID string `json:"sessionId"`
	ToolCall  struct {
		Title    string          `json:"title"`
		Kind     string          `json:"kind"`
		RawInput json.RawMessage `json:"rawInput,omitempty"`
	} `json:"toolCall"`
	Options []struct {
		ID   string `json:"optionId"`
		Kind string `json:"kind"`
	} `json:"options"`
}

func (c *connection) dispatchRequest(message rpcMessage) {
	var params permissionRequest
	var stream *chatStream
	if message.Method == "session/request_permission" && json.Unmarshal(message.Params, &params) == nil {
		stream = c.activeStream(params.SessionID)
	}
	// Capture the turn while reading the request, before the session can be
	// released and reused by another prompt with a different policy.
	go func() {
		response := rpcMessage{ID: message.ID}
		if message.Method == "session/request_permission" {
			option := ""
			if stream != nil {
				option = stream.selectPermission(params)
			}
			selected := map[string]string{"outcome": "cancelled"}
			if option != "" {
				selected["outcome"], selected["optionId"] = "selected", option
			}
			response.Result, _ = json.Marshal(map[string]any{"outcome": selected})
		} else {
			response.Error = &rpcError{Code: -32601, Message: "method not found"}
		}
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		_, _ = c.send(ctx, response)
	}()
}

func (s *chatStream) selectPermission(request permissionRequest) string {
	// Never hold the stream lock while waiting for a human or grant a persistent permission.
	if s.policy == "request" && s.approve != nil {
		s.permissionMu.Lock()
		defer s.permissionMu.Unlock()
		if s.ctx.Err() != nil {
			return ""
		}
		var yes, no string
		for _, opt := range request.Options {
			switch opt.Kind {
			case "allow_once":
				yes = opt.ID
			case "reject_once":
				no = opt.ID
			}
		}
		if yes == "" {
			return no
		}
		b, _ := json.Marshal(request.ToolCall)
		if s.approve(s.ctx, string(b)) && s.ctx.Err() == nil {
			return yes
		}
		return no
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.ctx.Err() != nil {
		return ""
	}
	allow := false
	switch s.policy {
	case "allow", "bypass":
		allow = true
	case "auto-detection":
		switch strings.ToLower(request.ToolCall.Kind) {
		case "read", "search", "fetch", "think":
			allow = true
		}
	}
	kind := "allow"
	if !allow {
		kind = "reject"
		tool := firstNonEmpty(singleLine(request.ToolCall.Title), singleLine(request.ToolCall.Kind), "tool")
		s.enqueue(&llmprovider.Message{Reasoning: "[ACP permission denied: " + tool + "]\n"}, "", nil)
	}
	for _, preferred := range []string{kind + "_once", kind + "_always"} {
		for _, option := range request.Options {
			if option.Kind == preferred && option.ID != "" {
				return option.ID
			}
		}
	}
	return ""
}
