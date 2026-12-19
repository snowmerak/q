package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	sdk "github.com/snowmerak/decisions"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
)

// The dedicated catalog includes protocol metadata and the configured default.
func registerDecisionRoutes(mux *http.ServeMux, reg *decisions.Registry) {
	mux.HandleFunc("GET /v1/decisions/models", func(w http.ResponseWriter, r *http.Request) {
		models := reg.ListModels()
		if models == nil {
			models = []decisions.ModelInfo{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": models, "default_model_id": reg.DefaultModelID()})
	})
	mux.HandleFunc("POST /v1/decisions", func(w http.ResponseWriter, r *http.Request) {
		if reg == nil {
			writeError(w, http.StatusServiceUnavailable, errors.New("no Decisions provider available"))
			return
		}
		var req decisionRequest
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
		if err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(w, status, err)
			return
		}
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		input, questions, err := req.decode()
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		model := strings.TrimSpace(req.Model)
		if model == "" {
			model = reg.DefaultModelID()
		}
		// Registry.Resolve also accepts arbitrary dynamic names. Public callers
		// can only select configured aliases, the default or filtered discoveries.
		if !isDecisionModel(reg, model) {
			writeError(w, http.StatusBadRequest, errors.New("unknown Decisions model"))
			return
		}
		response, err := reg.Evaluate(r.Context(), model, input, questions)
		if err != nil {
			writeDecisionError(w, err)
			return
		}
		answers := make([]map[string]any, 0, len(req.Questions))
		for _, q := range req.Questions {
			answers = append(answers, q.answer(response.Answers[q.Name]))
		}
		// Normalize the validated raw fields to retain cost and cache details.
		var usage llmprovider.Usage
		if err := json.Unmarshal(response.Usage.Raw, &usage); err != nil {
			writeError(w, http.StatusBadGateway, errors.New("invalid Decisions usage"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"model": model, "answers": answers, "usage": usage.ResponseFields()})
	})
}

func isDecisionModel(reg *decisions.Registry, id string) bool {
	if id == "" {
		return false
	}
	if id == reg.DefaultModelID() {
		return true
	}
	for _, m := range reg.ListModels() {
		if m.ID == id {
			return true
		}
	}
	return false
}

func writeDecisionError(w http.ResponseWriter, err error) {
	var api *sdk.APIError
	switch {
	case errors.Is(err, sdk.ErrInvalidRequest), errors.Is(err, sdk.ErrUnsupported):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, decisions.ErrUnknownModel):
		writeError(w, http.StatusServiceUnavailable, errors.New("Decisions model unavailable"))
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, errors.New("Decisions provider timed out"))
	case errors.As(err, &api) && api.StatusCode >= 400 && api.StatusCode <= 599:
		writeError(w, api.StatusCode, api)
	default:
		// Transport errors may contain private endpoints.
		writeError(w, http.StatusBadGateway, errors.New("Decisions provider request failed"))
	}
}

type decisionRequest struct {
	Model     string             `json:"model"`
	Input     json.RawMessage    `json:"input"`
	Questions []decisionQuestion `json:"questions"`
	Stream    bool               `json:"stream"`
}

type decisionQuestion struct {
	Name         string            `json:"name"`
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     *sdk.NoulCriteria `json:"criteria,omitempty"`
	Choices      []sdk.Choice      `json:"choices,omitempty"`
	Levels       []sdk.Level       `json:"levels,omitempty"`
}

func (req decisionRequest) decode() (sdk.Input, sdk.Questions, error) {
	if req.Stream {
		return sdk.Input{}, nil, errors.New("Decisions does not support streaming")
	}
	if len(req.Questions) == 0 {
		return sdk.Input{}, nil, errors.New("questions must not be empty")
	}
	questions := make(sdk.Questions, len(req.Questions))
	for _, q := range req.Questions {
		if _, ok := questions[q.Name]; ok {
			return sdk.Input{}, nil, fmt.Errorf("duplicate question %q", q.Name)
		}
		switch q.Type {
		case "predicate", "noul":
			questions[q.Name] = sdk.NoulQuestion{Instructions: q.Instructions, Criteria: q.Criteria}
		case "choice":
			questions[q.Name] = sdk.ChoicesQuestion{Instructions: q.Instructions, Choices: q.Choices}
		case "score":
			questions[q.Name] = sdk.ScoreQuestion{Instructions: q.Instructions, Levels: q.Levels}
		case "box":
			questions[q.Name] = sdk.BoxQuestion{Instructions: q.Instructions}
		default:
			return sdk.Input{}, nil, fmt.Errorf("unsupported question type %q", q.Type)
		}
	}
	input, err := decisionInput(req.Input)
	return input, questions, err
}

func (q decisionQuestion) answer(value sdk.Answer) map[string]any {
	a := map[string]any{"name": q.Name}
	switch v := value.(type) {
	case sdk.NoulAnswer:
		a["type"], a["probability"] = "predicate", v.Probability
		if v.Confidence != nil {
			a["confidence"] = *v.Confidence
		}
	case sdk.ChoiceAnswer:
		a["type"], a["choice"], a["confidence"] = "choice", v.Choice, v.Confidence
		probs := make([]map[string]any, 0, len(q.Choices))
		for _, c := range q.Choices {
			probs = append(probs, map[string]any{"value": c.Value, "probability": v.Probabilities[c.Value]})
		}
		a["probabilities"] = probs
	case sdk.ScoreAnswer:
		a["type"], a["score"], a["confidence"] = "score", v.Score, v.Confidence
		probs := make([]map[string]any, 0, len(q.Levels))
		for i := range q.Levels {
			probs = append(probs, map[string]any{"value": i, "probability": v.Probabilities[i]})
		}
		a["probabilities"] = probs
	case sdk.BoxAnswer:
		a["type"], a["box"] = "box", v.Box
		if v.Confidence != nil {
			a["confidence"] = *v.Confidence
		}
	case sdk.RefusalAnswer:
		a["type"] = "refusal"
	}
	return a
}
