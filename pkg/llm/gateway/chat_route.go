package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
)

type chatResult struct {
	response *llmprovider.ChatResponse
	stream   *routedStream
}

func (g *Gateway) startChat(ctx context.Context, original llmprovider.ChatRequest, streaming bool, incoming http.Header) (chatResult, *modelAttempt, error) {
	var result chatResult
	selected, err := g.dispatch(ctx, original.Model, func(a *modelAttempt) error {
		req := original
		if incoming != nil {
			req.Headers = selectedHeaders(incoming, a.route.forwardHeaders)
		}
		if a.meta.Fallback {
			req.ConversationID = ""
			req.Extra = cloneAnyMap(req.Extra)
			for _, key := range []string{"conversation", "previous_response_id", "cache_affinity_id", "prompt_cache_key"} {
				delete(req.Extra, key)
			}
			req.Headers = req.Headers.Clone()
			req.Headers.Del("X-Session-Id")
			req.Headers.Del("X-Grok-Conv-Id")
		}
		if a.effort != "" {
			req.ReasoningEffort = a.effort
		}
		var behavior ModelBehavior
		if incoming == nil || a.grouped {
			req, behavior = applyModelBehavior(g.modelBehaviors, a.meta.ActualModel, req)
		}
		req.Model = a.backend
		// Each candidate gets its own stable key. Never forward a primary
		// provider thread or its cache key to a fallback.
		groupCache := a.grouped && strings.HasPrefix(original.ConversationID, gatewayCacheConversationPrefix)
		if groupCache {
			req.ConversationID = CacheConversationID(original.ConversationID, a.meta.ActualModel)
		}
		req, conversation, err := preparePromptCache(a.route, req)
		if err != nil {
			if errors.Is(err, errAnthropicCachePolicy) {
				return requestError{err}
			}
			return err
		}
		if groupCache && strings.HasPrefix(conversation, gatewayCacheConversationPrefix) {
			conversation = original.ConversationID
		}
		if streaming {
			stream, err := a.route.chatStream(a.ctx, req, conversation)
			if err != nil {
				return err
			}
			result.stream, err = routeStream(a, stream, conversation)
			return err
		}
		response, err := a.route.provider.Chat(a.ctx, req)
		if err != nil {
			return err
		}
		response.ModelMetadata = a.metadata(response.Model)
		response.Model = original.Model
		if response.ConversationID == "" {
			response.ConversationID = conversation
		}
		if behavior.AllowMissingFinishReason && len(response.Choices) > 0 && response.Choices[0].FinishReason == "" {
			response.Choices[0].FinishReason = "stop"
		}
		result.response = response
		return nil
	})
	return result, selected, err
}

// Read at most the first chunk before committing a grouped HTTP response.
// Subsequent errors belong to this stream and cannot trigger a replay.
type routedStream struct {
	llmprovider.Stream
	attempt      *modelAttempt
	first        *llmprovider.ChatChunk
	conversation string
}

func routeStream(a *modelAttempt, stream llmprovider.Stream, conversation string) (*routedStream, error) {
	s := &routedStream{Stream: stream, attempt: a, conversation: conversation}
	if a.grouped {
		first, err := stream.Recv()
		if err != nil {
			stream.Close()
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		s.first = first
	}
	return s, nil
}

func (s *routedStream) Recv() (*llmprovider.ChatChunk, error) {
	chunk := s.first
	s.first = nil
	if chunk == nil {
		var err error
		chunk, err = s.Stream.Recv()
		if err != nil {
			s.attempt.cancel()
			return nil, err
		}
	}
	chunk.ModelMetadata = s.attempt.metadata(chunk.Model)
	chunk.Model = s.attempt.meta.RequestedModel
	if chunk.ConversationID != "" {
		s.conversation = chunk.ConversationID
	}
	chunk.ConversationID = s.conversation
	return chunk, nil
}

func (s *routedStream) Close() error {
	s.attempt.cancel()
	return s.Stream.Close()
}

func (s *routedStream) ResponseHeaders() http.Header {
	if h, ok := s.Stream.(llmprovider.ResponseHeaderer); ok {
		return h.ResponseHeaders()
	}
	return nil
}
