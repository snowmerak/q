package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/snowmerak/decisions"
)

// DecisionAPI clients encode image assets in a user message. Recover the
// named assets for Jev and Gemini without fetching remote image URLs.
func decisionInput(raw json.RawMessage) (sdk.Input, error) {
	var input sdk.Input
	if len(raw) == 0 || (raw[0] != '"' && raw[0] != '{' && raw[0] != '[') {
		return input, errors.New("input must be text, an object or an array")
	}
	input.State = raw
	if raw[0] != '[' {
		return input, nil
	}
	var messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &messages) != nil || len(messages) == 0 || messages[0].Role == "" {
		return input, nil
	}
	var text []string
	input.Assets = make(map[string]sdk.ImageAsset)
	for _, msg := range messages {
		if msg.Role != "user" || len(msg.Content) == 0 {
			return input, errors.New("expected a user message with content")
		}
		var content string
		if json.Unmarshal(msg.Content, &content) == nil && msg.Content[0] == '"' {
			text = append(text, content)
			continue
		}
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL string `json:"image_url"`
		}
		if json.Unmarshal(msg.Content, &parts) != nil || len(parts) == 0 {
			return input, errors.New("invalid Decisions message content")
		}
		for i, part := range parts {
			switch part.Type {
			case "input_text":
				text = append(text, part.Text)
			case "input_image":
				header, data, ok := strings.Cut(part.ImageURL, ";base64,")
				format, image := strings.CutPrefix(header, "data:image/")
				if !ok || !image {
					return input, errors.New("input_image requires a base64 image data URL")
				}
				name := fmt.Sprintf("image_%d", len(input.Assets)+1)
				if i > 0 && parts[i-1].Type == "input_text" && strings.HasPrefix(parts[i-1].Text, "Image asset: ") {
					name = strings.TrimPrefix(parts[i-1].Text, "Image asset: ")
					text = text[:len(text)-1]
				}
				if _, exists := input.Assets[name]; exists {
					return input, fmt.Errorf("duplicate image asset %q", name)
				}
				input.Assets[name] = sdk.ImageAsset{Format: format, DataBase64: data}
			default:
				return input, fmt.Errorf("unsupported Decisions input type %q", part.Type)
			}
		}
	}
	input.State = strings.Join(text, "\n")
	return input, nil
}
