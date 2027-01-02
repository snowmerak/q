// Package gemini adapts the native Gemini API to llmprovider's common surface.
package gemini

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"

	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
)

const (
	defaultBaseURL     = "https://generativelanguage.googleapis.com/v1beta"
	signatureCacheSize = 1024
)

// SafetySetting configures one of Gemini's adjustable content filters.
type SafetySetting struct {
	Category  string `json:"category"`
	Threshold string `json:"threshold"`
}

type config struct {
	baseURL        string
	apiKey         string
	httpClient     *http.Client
	headers        http.Header
	body           map[string]any
	safetySettings []SafetySetting
}

type Option func(*config)

func WithBaseURL(baseURL string) Option { return func(c *config) { c.baseURL = baseURL } }
func WithAPIKey(apiKey string) Option   { return func(c *config) { c.apiKey = apiKey } }

func WithHTTPClient(client *http.Client) Option {
	return func(c *config) {
		if client != nil {
			c.httpClient = client
		}
	}
}

func WithHeader(key, value string) Option {
	return func(c *config) { c.headers.Set(key, value) }
}

func WithBodyField(key string, value any) Option {
	return func(c *config) {
		if key != "" {
			c.body[key] = value
		}
	}
}

// WithSafetySettings replaces the default list for chat requests.
func WithSafetySettings(settings []SafetySetting) Option {
	return func(c *config) { c.safetySettings = append([]SafetySetting{}, settings...) }
}

type Provider struct {
	config config

	signatureMu      sync.Mutex
	toolCallMetadata map[string]toolCallMetadata
	signatureIDs     [signatureCacheSize]string
	nextSignature    int
}

type toolCallMetadata struct {
	nativeID         string
	thoughtSignature string
}

func New(opts ...Option) *Provider {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if strings.TrimSpace(apiKey) == "" {
		apiKey = os.Getenv("GOOGLE_API_KEY")
	}
	cfg := config{
		baseURL: defaultBaseURL, apiKey: apiKey, httpClient: http.DefaultClient,
		headers: make(http.Header), body: make(map[string]any),
		safetySettings: []SafetySetting{
			{Category: "HARM_CATEGORY_HARASSMENT", Threshold: "OFF"},
			{Category: "HARM_CATEGORY_HATE_SPEECH", Threshold: "OFF"},
			{Category: "HARM_CATEGORY_SEXUALLY_EXPLICIT", Threshold: "OFF"},
			{Category: "HARM_CATEGORY_DANGEROUS_CONTENT", Threshold: "OFF"},
		},
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	return &Provider{config: cfg, toolCallMetadata: make(map[string]toolCallMetadata)}
}

func (p *Provider) Close() error { return nil }

func normalizeModelID(model string) string { return strings.TrimPrefix(model, "models/") }

func geminiReasoningProfile(modelID string, supported bool) *llmprovider.ReasoningCapabilities {
	if !supported {
		return nil
	}
	pro := slices.Contains(strings.Split(modelID, "-"), "pro")
	profile := &llmprovider.ReasoningCapabilities{
		Supported: true, Control: llmprovider.ReasoningControlEffort, DefaultEffort: "medium",
		SupportedEfforts: []string{"minimal", "low", "medium", "high"}, SupportsMaxTokens: true,
	}
	switch {
	case strings.HasPrefix(modelID, "gemini-3"):
		profile.Mandatory = true
		profile.SupportsMaxTokens = false
		if pro {
			profile.SupportedEfforts = []string{"low", "high"}
			profile.DefaultEffort = "high"
		}
	case strings.HasPrefix(modelID, "gemini-2.5"):
		if pro {
			profile.SupportedEfforts = []string{"low", "medium", "high", "xhigh"}
			profile.Mandatory = true
		} else {
			profile.SupportedEfforts = []string{"none", "minimal", "low", "medium", "high"}
		}
	}
	return profile
}

func (p *Provider) ListModels(ctx context.Context) ([]llmprovider.Model, error) {
	models := make([]llmprovider.Model, 0)
	query := url.Values{"pageSize": {"1000"}}
	for {
		response, err := p.doRequest(ctx, http.MethodGet, "/models?"+query.Encode(), nil, nil, false)
		if err != nil {
			return nil, err
		}
		var page struct {
			Models []struct {
				Name             string   `json:"name"`
				Methods          []string `json:"supportedGenerationMethods"`
				InputTokenLimit  int64    `json:"inputTokenLimit"`
				OutputTokenLimit int64    `json:"outputTokenLimit"`
				Thinking         bool     `json:"thinking"`
			} `json:"models"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := decodeResponse(response, &page); err != nil {
			return nil, err
		}
		for _, item := range page.Models {
			if !slices.Contains(item.Methods, "generateContent") && !slices.Contains(item.Methods, "embedContent") {
				continue
			}
			model := llmprovider.Model{
				ID: normalizeModelID(item.Name), Object: "model", OwnedBy: "google",
				ContextLength: item.InputTokenLimit, MaxOutputTokens: item.OutputTokenLimit,
			}
			if reasoning := geminiReasoningProfile(model.ID, item.Thinking); reasoning != nil {
				model.Capabilities = &llmprovider.ModelCapabilities{Reasoning: reasoning}
			}
			models = append(models, model)
		}
		if page.NextPageToken == "" {
			return models, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
}

func (p *Provider) Chat(ctx context.Context, request llmprovider.ChatRequest) (*llmprovider.ChatResponse, error) {
	model := normalizeModelID(request.Model)
	response, err := p.generate(ctx, model, request, false)
	if err != nil {
		return nil, err
	}
	var result generationResponse
	if err := decodeResponse(response, &result); err != nil {
		return nil, err
	}
	if err := result.promptBlockError(); err != nil {
		return nil, err
	}
	if result.ModelVersion != "" {
		model = result.ModelVersion
	}
	chat := &llmprovider.ChatResponse{
		ID: result.ID, Object: "chat.completion", Model: model, Headers: response.Header.Clone(),
		Choices: make([]llmprovider.Choice, 0, len(result.Candidates)),
	}
	if result.Usage != nil {
		chat.Usage = result.Usage.normalize()
	}
	for _, candidate := range result.Candidates {
		var state candidateState
		message := state.message(p, candidate.Content.Parts, true)
		chat.Choices = append(chat.Choices, llmprovider.Choice{
			Index: candidate.Index, Message: message, FinishReason: finishReason(candidate.FinishReason, state.toolCount > 0),
		})
	}
	return chat, nil
}

func (p *Provider) ChatStream(ctx context.Context, request llmprovider.ChatRequest) (llmprovider.Stream, error) {
	model := normalizeModelID(request.Model)
	response, err := p.generate(ctx, model, request, true)
	if err != nil {
		return nil, err
	}
	return newSSEStream(p, model, response), nil
}

func (p *Provider) generate(ctx context.Context, model string, request llmprovider.ChatRequest, stream bool) (*http.Response, error) {
	if model == "" {
		return nil, errors.New("gemini: model is required")
	}
	contents, system, err := p.convertMessages(request.Messages)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"safetySettings": p.config.safetySettings}
	maps.Copy(payload, p.config.body)
	maps.Copy(payload, request.Extra)
	for _, field := range []string{"stream_options", "prompt_cache_key", "prompt_cache_retention", "safety_identifier"} {
		delete(payload, field)
	}
	payload["contents"] = contents
	if system != "" {
		payload["systemInstruction"] = content{Parts: []part{{Text: &system}}}
	}
	if err := setGenerationConfig(payload, model, request); err != nil {
		return nil, err
	}
	if err := setTools(payload, request); err != nil {
		return nil, err
	}
	action := ":generateContent"
	if stream {
		action = ":streamGenerateContent?alt=sse"
	}
	return p.doRequest(ctx, http.MethodPost, "/models/"+url.PathEscape(model)+action, payload, request.Headers, stream)
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type part struct {
	Text             *string           `json:"text,omitempty"`
	InlineData       *inlineData       `json:"inlineData,omitempty"`
	FunctionCall     *functionCall     `json:"functionCall,omitempty"`
	FunctionResponse *functionResponse `json:"functionResponse,omitempty"`
	Thought          bool              `json:"thought,omitempty"`
	ThoughtSignature string            `json:"thoughtSignature,omitempty"`
}

type inlineData struct {
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

type functionCall struct {
	ID   string                     `json:"id,omitempty"`
	Name string                     `json:"name"`
	Args map[string]json.RawMessage `json:"args"`
}

type functionResponse struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Response any    `json:"response"`
}

type toolCallReference struct {
	call     *functionCall
	position int
}

func (p *Provider) convertMessages(messages []llmprovider.Message) ([]content, string, error) {
	contents := make([]content, 0, len(messages))
	var system []string
	toolCalls := make(map[string]toolCallReference)
	nextToolPosition := 0
	for index := 0; index < len(messages); index++ {
		message := messages[index]
		var parts []part
		role := "user"
		switch message.Role {
		case llmprovider.RoleSystem, llmprovider.RoleDeveloper:
			if text := message.TextContent(); text != "" {
				system = append(system, text)
			}
			continue
		case llmprovider.RoleUser:
			var err error
			parts, err = userParts(message)
			if err != nil {
				return nil, "", err
			}
		case llmprovider.RoleAssistant:
			role = "model"
			if text := message.TextContent(); text != "" {
				parts = append(parts, part{Text: &text})
			}
			for _, call := range message.ToolCalls {
				name := call.Function.Name
				args := make(map[string]json.RawMessage)
				if raw := strings.TrimSpace(call.Function.Arguments); raw != "" {
					if err := json.Unmarshal([]byte(raw), &args); err != nil || args == nil {
						return nil, "", fmt.Errorf("gemini: arguments for function %q must be a JSON object", name)
					}
				}
				metadata := p.cachedToolCall(call.ID)
				nativeCall := &functionCall{ID: metadata.nativeID, Name: name, Args: args}
				if call.ID != "" {
					toolCalls[call.ID] = toolCallReference{call: nativeCall, position: nextToolPosition}
					nextToolPosition++
				}
				parts = append(parts, part{FunctionCall: nativeCall, ThoughtSignature: metadata.thoughtSignature})
			}
		case llmprovider.RoleTool:
			end := index + 1
			for end < len(messages) && messages[end].Role == llmprovider.RoleTool {
				end++
			}
			var err error
			parts, err = convertToolResults(messages[index:end], toolCalls)
			if err != nil {
				return nil, "", err
			}
			index = end - 1
		default:
			return nil, "", fmt.Errorf("gemini: unsupported message role %q", message.Role)
		}
		if len(parts) == 0 {
			continue
		}
		if last := len(contents) - 1; last >= 0 && contents[last].Role == role {
			contents[last].Parts = append(contents[last].Parts, parts...)
		} else {
			contents = append(contents, content{Role: role, Parts: parts})
		}
	}
	if len(contents) == 0 {
		return nil, "", errors.New("gemini: at least one message with content is required")
	}
	return contents, strings.Join(system, "\n\n"), nil
}

func convertToolResults(messages []llmprovider.Message, calls map[string]toolCallReference) ([]part, error) {
	parts := make([]part, 0, len(messages))
	positions := make(map[*functionResponse]int, len(messages))
	for _, message := range messages {
		result := &functionResponse{Name: message.Name}
		if reference, ok := calls[message.ToolCallID]; ok {
			result.ID, result.Name = reference.call.ID, reference.call.Name
			positions[result] = reference.position
		}
		if result.Name == "" {
			return nil, fmt.Errorf("gemini: function name missing for tool result %q", message.ToolCallID)
		}
		text := message.TextContent()
		var object map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &object) == nil && object != nil {
			result.Response = object
		} else {
			result.Response = map[string]any{"result": text}
		}
		parts = append(parts, part{FunctionResponse: result})
	}
	// Restore call order for parallel results, including calls without native IDs.
	if len(positions) == len(parts) && len(parts) > 1 {
		slices.SortStableFunc(parts, func(a, b part) int {
			return cmp.Compare(positions[a.FunctionResponse], positions[b.FunctionResponse])
		})
	}
	return parts, nil
}

func userParts(message llmprovider.Message) ([]part, error) {
	parts := make([]part, 0, 1+len(message.ContentParts))
	if message.Content != "" {
		parts = append(parts, part{Text: &message.Content})
	}
	for _, block := range message.ContentParts {
		kind, _ := block["type"].(string)
		switch kind {
		case "text", "input_text":
			if text, ok := block["text"].(string); ok && text != "" {
				parts = append(parts, part{Text: &text})
			}
		case "input_audio":
			audio, _ := block["input_audio"].(map[string]any)
			format, _ := audio["format"].(string)
			data, _ := audio["data"].(string)
			if format == "" || data == "" {
				return nil, errors.New("gemini: input_audio requires format and data")
			}
			if format == "mp3" {
				format = "mpeg"
			}
			parts = append(parts, part{InlineData: &inlineData{MIMEType: "audio/" + format, Data: data}})
		case "image_url", "video_url":
			var imageURL string
			switch image := block[kind].(type) {
			case map[string]any:
				imageURL, _ = image["url"].(string)
			case map[string]string:
				imageURL = image["url"]
			case string:
				imageURL = image
			}
			metadata, data, _ := strings.Cut(imageURL, ",")
			mime, isData := strings.CutPrefix(metadata, "data:")
			mime, isBase64 := strings.CutSuffix(mime, ";base64")
			if !isData || !isBase64 || mime == "" || data == "" {
				return nil, errors.New("gemini: media URL must be a base64 data URL with a MIME type")
			}
			parts = append(parts, part{InlineData: &inlineData{MIMEType: mime, Data: data}})
		}
	}
	return parts, nil
}

func setGenerationConfig(payload map[string]any, model string, request llmprovider.ChatRequest) error {
	native, _ := payload["generationConfig"].(map[string]any)
	generation := maps.Clone(native)
	if generation == nil {
		generation = make(map[string]any)
	}
	if request.Temperature != nil {
		generation["temperature"] = *request.Temperature
	}
	if request.TopP != nil {
		generation["topP"] = *request.TopP
	}
	if request.MaxCompletionTokens != nil {
		generation["maxOutputTokens"] = *request.MaxCompletionTokens
	} else if request.MaxTokens != nil {
		generation["maxOutputTokens"] = *request.MaxTokens
	}
	if len(request.Stop) != 0 {
		generation["stopSequences"] = request.Stop
	}
	thinking, err := thinkingConfig(model, request.ReasoningEffort, payload["reasoning"])
	if err != nil {
		return err
	}
	delete(payload, "reasoning")
	if thinking != nil {
		generation["thinkingConfig"] = thinking
	}
	if len(generation) > 0 {
		payload["generationConfig"] = generation
	}
	return nil
}

func thinkingConfig(model, effort string, extra any) (map[string]any, error) {
	var reasoning struct {
		Effort    string `json:"effort"`
		Enabled   *bool  `json:"enabled"`
		MaxTokens *int   `json:"max_tokens"`
	}
	if extra != nil {
		data, err := json.Marshal(extra)
		if err != nil {
			return nil, fmt.Errorf("gemini: encode reasoning: %w", err)
		}
		if err := json.Unmarshal(data, &reasoning); err != nil {
			return nil, fmt.Errorf("gemini: decode reasoning: %w", err)
		}
	}
	if effort == "" {
		effort = reasoning.Effort
	}
	effort = strings.ToLower(strings.TrimSpace(effort))
	if effort == "" && reasoning.Enabled == nil && reasoning.MaxTokens == nil {
		return nil, nil
	}
	model = normalizeModelID(model)
	profile := geminiReasoningProfile(model, true)
	disabled := (reasoning.Enabled != nil && !*reasoning.Enabled) || effort == "off" || effort == "none"
	thinking := map[string]any{"includeThoughts": !disabled}
	if !profile.SupportsMaxTokens {
		switch {
		case disabled:
			effort = profile.SupportedEfforts[0]
		case effort == "xhigh" || effort == "max" || (effort == "medium" && !slices.Contains(profile.SupportedEfforts, effort)):
			effort = "high"
		case effort == "minimal" && !slices.Contains(profile.SupportedEfforts, effort):
			effort = "low"
		}
		if slices.Contains(profile.SupportedEfforts, effort) {
			thinking["thinkingLevel"] = strings.ToUpper(effort)
		}
		return thinking, nil
	}
	budgets := map[string]int{"minimal": 512, "low": 1024, "medium": 8192, "high": 24576, "xhigh": 32768, "max": 32768}
	budget, hasBudget := budgets[effort]
	switch {
	case disabled:
		budget, hasBudget = 0, true
	case reasoning.MaxTokens != nil:
		budget, hasBudget = *reasoning.MaxTokens, true
	}
	if hasBudget {
		clamped := budget
		if strings.HasPrefix(model, "gemini-2.5") {
			if profile.Mandatory {
				clamped = min(32768, max(128, budget))
			} else {
				clamped = min(24576, max(0, budget))
			}
		}
		thinking["thinkingBudget"] = clamped
		thinking["includeThoughts"] = !disabled && budget != 0 && clamped != 0
	}
	return thinking, nil
}

func setTools(payload map[string]any, request llmprovider.ChatRequest) error {
	if len(request.Tools) > 0 {
		declarations := make([]map[string]any, 0, len(request.Tools))
		for _, tool := range request.Tools {
			if tool.Type != llmprovider.ToolTypeFunction || tool.Function.Name == "" {
				return errors.New("gemini: only named function tools are supported")
			}
			declaration := map[string]any{"name": tool.Function.Name}
			if tool.Function.Description != "" {
				declaration["description"] = tool.Function.Description
			}
			if tool.Function.Parameters != nil {
				declaration["parameters"] = sanitizeSchema(tool.Function.Parameters)
			}
			declarations = append(declarations, declaration)
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": declarations}}
	}
	if request.ToolChoice == nil {
		return nil
	}
	var mode llmprovider.ToolChoiceMode
	var name string
	switch choice := request.ToolChoice.(type) {
	case llmprovider.ToolChoiceMode:
		mode = choice
	case string:
		mode = llmprovider.ToolChoiceMode(choice)
	case map[string]any:
		mode = llmprovider.ToolChoiceRequired
		name, _ = choice["name"].(string)
		switch function := choice["function"].(type) {
		case map[string]any:
			name, _ = function["name"].(string)
		case map[string]string:
			name = function["name"]
		}
		if name == "" {
			return errors.New("gemini: named tool choice requires a name")
		}
	}
	var nativeMode string
	switch mode {
	case llmprovider.ToolChoiceNone:
		nativeMode = "NONE"
	case llmprovider.ToolChoiceAuto:
		nativeMode = "AUTO"
	case llmprovider.ToolChoiceRequired:
		nativeMode = "ANY"
	default:
		return errors.New("gemini: invalid tool choice")
	}
	choice := map[string]any{"mode": nativeMode}
	if name != "" {
		choice["allowedFunctionNames"] = []string{name}
	}
	payload["toolConfig"] = map[string]any{"functionCallingConfig": choice}
	return nil
}

func sanitizeSchema(value any) any {
	switch value := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(value))
		for key, item := range value {
			switch key {
			case "$schema", "additionalProperties":
				continue
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas":
				if named, ok := item.(map[string]any); ok {
					properties := make(map[string]any, len(named))
					for name, schema := range named {
						properties[name] = sanitizeSchema(schema)
					}
					result[key] = properties
					continue
				}
			}
			result[key] = sanitizeSchema(item)
		}
		sanitizeSchemaTypes(result)
		return result
	case []any:
		items := make([]any, len(value))
		for index, item := range value {
			items[index] = sanitizeSchema(item)
		}
		return items
	case []map[string]any:
		items := make([]any, len(value))
		for index, item := range value {
			items[index] = sanitizeSchema(item)
		}
		return items
	default:
		return value
	}
}

func sanitizeSchemaTypes(schema map[string]any) {
	var types []string
	switch value := schema["type"].(type) {
	case []string:
		types = value
	case []any:
		types = make([]string, 0, len(value))
		for _, item := range value {
			typ, ok := item.(string)
			if !ok {
				return
			}
			types = append(types, typ)
		}
	}
	switch {
	case len(types) == 1:
		schema["type"] = types[0]
	case len(types) == 2 && types[0] != types[1] && slices.Contains(types, "null"):
		for _, typ := range types {
			if typ != "null" {
				schema["type"] = typ
			}
		}
		schema["nullable"] = true
	case len(types) > 1:
		alternatives := make([]map[string]any, 0, len(types))
		for _, typ := range types {
			alternative := map[string]any{"type": typ}
			if existing, ok := schema["anyOf"]; ok {
				alternative["anyOf"] = existing
			}
			alternatives = append(alternatives, alternative)
		}
		delete(schema, "type")
		schema["anyOf"] = alternatives
	}
}

func (p *Provider) cachedToolCall(id string) toolCallMetadata {
	p.signatureMu.Lock()
	defer p.signatureMu.Unlock()
	return p.toolCallMetadata[id]
}

func (p *Provider) toolCall(part part, index int) llmprovider.ToolCall {
	nativeID := part.FunctionCall.ID
	id := nativeID
	if id == "" {
		id = "call_" + rand.Text()
	}
	if nativeID != "" || part.ThoughtSignature != "" {
		p.signatureMu.Lock()
		if _, known := p.toolCallMetadata[id]; !known {
			delete(p.toolCallMetadata, p.signatureIDs[p.nextSignature])
			p.signatureIDs[p.nextSignature] = id
			p.nextSignature = (p.nextSignature + 1) % len(p.signatureIDs)
		}
		p.toolCallMetadata[id] = toolCallMetadata{nativeID: nativeID, thoughtSignature: part.ThoughtSignature}
		p.signatureMu.Unlock()
	}
	args := part.FunctionCall.Args
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	// Args came from decoded JSON, so marshalling its values cannot fail.
	arguments, _ := json.Marshal(args)
	return llmprovider.ToolCall{
		Index: index, ID: id, Type: llmprovider.ToolTypeFunction,
		Function: llmprovider.FunctionCall{Name: part.FunctionCall.Name, Arguments: string(arguments)},
	}
}

func (p *Provider) Embed(ctx context.Context, request llmprovider.EmbeddingRequest) (*llmprovider.EmbeddingResponse, error) {
	model := normalizeModelID(request.Model)
	if model == "" {
		return nil, errors.New("gemini: model is required")
	}
	if request.EncodingFormat != "" && request.EncodingFormat != "float" {
		return nil, errors.New("gemini: embeddings support only float encoding")
	}
	type embedRequest struct {
		Model      string  `json:"model,omitempty"`
		Content    content `json:"content"`
		Dimensions *int    `json:"outputDimensionality,omitempty"`
	}
	makeRequest := func(text string) embedRequest {
		return embedRequest{Content: content{Parts: []part{{Text: &text}}}, Dimensions: request.Dimensions}
	}
	var input []string
	var payload any
	action := ":embedContent"
	switch value := request.Input.(type) {
	case string:
		payload = makeRequest(value)
	case []string:
		input = value
	case []any:
		input = make([]string, len(value))
		for index, item := range value {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("gemini: embedding input at index %d must be a string", index)
			}
			input[index] = text
		}
	default:
		return nil, errors.New("gemini: embedding input must be a string or array of strings")
	}
	if payload == nil {
		if len(input) == 0 {
			return nil, errors.New("gemini: embedding input batch is empty")
		}
		action = ":batchEmbedContents"
		batch := make([]embedRequest, 0, len(input))
		for _, text := range input {
			item := makeRequest(text)
			item.Model = "models/" + model
			batch = append(batch, item)
		}
		payload = map[string]any{"requests": batch}
	}
	response, err := p.doRequest(ctx, http.MethodPost, "/models/"+url.PathEscape(model)+action, payload, request.Headers, false)
	if err != nil {
		return nil, err
	}
	type vector struct {
		Values []float32 `json:"values"`
	}
	var result struct {
		Embedding  *vector       `json:"embedding"`
		Embeddings []vector      `json:"embeddings"`
		Usage      usageMetadata `json:"usageMetadata"`
	}
	if err := decodeResponse(response, &result); err != nil {
		return nil, err
	}
	vectors, expected := result.Embeddings, len(input)
	if action == ":embedContent" {
		expected = 1
		if result.Embedding == nil {
			return nil, errors.New("gemini: missing embedding in response")
		}
		vectors = []vector{*result.Embedding}
	}
	if len(vectors) != expected {
		return nil, fmt.Errorf("gemini: received %d embeddings, expected %d", len(vectors), expected)
	}
	data := make([]llmprovider.Embedding, 0, len(vectors))
	for index, vector := range vectors {
		data = append(data, llmprovider.Embedding{Object: "embedding", Index: index, Embedding: vector.Values})
	}
	if result.Usage.TotalTokens == nil {
		result.Usage.TotalTokens = result.Usage.PromptTokens
	}
	return &llmprovider.EmbeddingResponse{Object: "list", Model: model, Data: data, Usage: result.Usage.normalize(), Headers: response.Header.Clone()}, nil
}

func (p *Provider) doRequest(ctx context.Context, method, path string, payload any, headers http.Header, stream bool) (*http.Response, error) {
	if strings.TrimSpace(p.config.apiKey) == "" {
		return nil, errors.New("gemini: API key is required")
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("gemini: encode request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(p.config.baseURL, "/")+path, body)
	if err != nil {
		return nil, fmt.Errorf("gemini: create request: %w", err)
	}
	for _, source := range []http.Header{p.config.headers, headers} {
		for key, values := range source {
			key = http.CanonicalHeaderKey(key)
			switch key {
			case "X-Goog-Api-Key", "Authorization", "Content-Type", "Accept":
				continue
			}
			request.Header[key] = slices.Clone(values)
		}
	}
	request.Header.Set("x-goog-api-key", p.config.apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if stream {
		request.Header.Set("Accept", "text/event-stream")
	}
	response, err := p.config.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("gemini: request: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		var failure struct {
			Error *APIError `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&failure)
		return nil, apiError(response.StatusCode, failure.Error)
	}
	return response, nil
}

func decodeResponse(response *http.Response, result any) error {
	defer response.Body.Close()
	if err := json.NewDecoder(response.Body).Decode(result); err != nil {
		return fmt.Errorf("gemini: decode response: %w", err)
	}
	return nil
}

// APIError exposes the HTTP status and Gemini's structured error details.
type APIError struct {
	StatusCode int    `json:"-"`
	Code       int    `json:"code"`
	Message    string `json:"message"`
	Status     string `json:"status"`
}

func apiError(status int, details *APIError) *APIError {
	if details == nil {
		details = &APIError{}
	}
	details.StatusCode = status
	if details.Message == "" {
		details.Message = http.StatusText(status)
	}
	return details
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gemini: API error (HTTP %d): %s", e.StatusCode, e.Message)
}
func (e *APIError) HTTPStatusCode() int     { return e.StatusCode }
func (e *APIError) APIErrorMessage() string { return e.Message }
func (e *APIError) APIErrorType() string    { return e.Status }
func (e *APIError) APIErrorCode() any {
	if e.Code == 0 {
		return nil
	}
	return e.Code
}

var (
	_ llmprovider.Provider    = (*Provider)(nil)
	_ llmprovider.ModelLister = (*Provider)(nil)
	_ llmprovider.Embedder    = (*Provider)(nil)
	_ llmprovider.APIError    = (*APIError)(nil)
)
