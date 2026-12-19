package gateway

import (
	"encoding/json"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

func (a *modelAttempt) annotate(object map[string]json.RawMessage) {
	if object == nil {
		return
	}
	var upstream string
	_ = json.Unmarshal(object["model"], &upstream)
	object["model_metadata"] = mustJSON(a.metadata(upstream))
}

func rewriteTopLevelModel(data []byte, a *modelAttempt) []byte {
	model := a.meta.RequestedModel
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return data
	}
	encoded, err := json.Marshal(model)
	if err != nil {
		return data
	}
	a.annotate(object)
	object["model"] = encoded
	var usage llmprovider.Usage
	if raw, ok := object["usage"]; ok {
		_ = json.Unmarshal(raw, &usage)
	}
	object["usage"] = mustJSON(usage.ResponseFields())
	result, err := json.Marshal(object)
	if err != nil {
		return data
	}
	return result
}

func rewriteChatResponse(data []byte, model, conversationID string, usage *llmprovider.Usage, metadata *llmprovider.ModelRoute) []byte {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return data
	}
	encodedModel, err := json.Marshal(model)
	if err != nil {
		return data
	}
	object["model"] = encodedModel
	object["model_metadata"] = mustJSON(metadata)
	if usage == nil {
		delete(object, "usage")
	} else {
		object["usage"] = mustJSON(usage)
	}
	if conversationID != "" {
		encodedConversationID, encodeErr := json.Marshal(conversationID)
		if encodeErr != nil {
			return data
		}
		object["conversation_id"] = encodedConversationID
	}
	result, err := json.Marshal(object)
	if err != nil {
		return data
	}
	return result
}

// A provider may send just {"usage": ...} without the standard chunk
// envelope. Keep its extensions but always emit the final empty choices array.
func rewriteChatChunk(chunk *llmprovider.ChatChunk) []byte {
	if chunk.Usage == nil {
		return rewriteChatResponse(chunk.Raw, chunk.Model, chunk.ConversationID, nil, chunk.ModelMetadata)
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(chunk.Raw, &object) != nil || object == nil {
		return mustJSON(chunk)
	}
	// Unmarshaling into the existing map overwrites only the chunk fields.
	normalized := mustJSON(chunk)
	if json.Unmarshal(normalized, &object) != nil {
		return normalized
	}
	return mustJSON(object)
}

func rewriteResponseEventModel(data []byte, a *modelAttempt, event string, usage *llmprovider.Usage) []byte {
	model := a.meta.RequestedModel
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return data
	}
	encoded, _ := json.Marshal(model)
	if _, ok := object["model"]; ok {
		a.annotate(object)
		object["model"] = encoded
	}
	var kind string
	if json.Unmarshal(object["type"], &kind) == nil && kind != "" {
		event = kind
	}
	terminal := event == "response.completed" || event == "response.incomplete" || event == "response.failed"
	collect := func(fields map[string]json.RawMessage) {
		if raw, ok := fields["usage"]; ok {
			var snapshot llmprovider.Usage
			if json.Unmarshal(raw, &snapshot) == nil {
				usage.Merge(snapshot)
			}
			delete(fields, "usage")
		}
	}
	collect(object)
	if rawResponse, ok := object["response"]; ok {
		var response map[string]json.RawMessage
		if json.Unmarshal(rawResponse, &response) == nil && response != nil {
			a.annotate(response)
			response["model"] = encoded
			collect(response)
			if terminal {
				response["usage"] = mustJSON(usage.ResponseFields())
			}
			if rewritten, err := json.Marshal(response); err == nil {
				object["response"] = rewritten
			}
		}
	} else if terminal && object != nil {
		if _, ok := object["model"]; !ok {
			a.annotate(object)
			object["model"] = encoded
		}
		object["usage"] = mustJSON(usage.ResponseFields())
	}
	result, err := json.Marshal(object)
	if err != nil {
		return data
	}
	return result
}
