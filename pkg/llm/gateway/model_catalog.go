package gateway

import (
	"fmt"
	"net/http"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
)

// Combine catalogs only for public discovery. Q's chat model picker continues
// to use Gateway.Models, and each inference endpoint keeps its own routing.
type modelCatalog struct {
	gateway   *Gateway
	decisions *decisions.Registry
}

func (c modelCatalog) handleModels(w http.ResponseWriter, r *http.Request) {
	models := []llmprovider.Model{}
	if c.gateway != nil {
		var err error
		models, err = c.gateway.Models(r.Context())
		if err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
	}
	if judges := c.decisions.ListModels(); len(judges) > 0 {
		positions := make(map[string]int, len(models))
		for i, m := range models {
			positions[m.ID] = i
		}
		for _, judge := range judges {
			if i, ok := positions[judge.ID]; ok {
				models[i] = withDecisions(models[i], judge)
			} else {
				models = append(models, withDecisions(llmprovider.Model{}, judge))
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": models})
}

func (c modelCatalog) handleModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var model llmprovider.Model
	var err error
	if c.gateway != nil {
		model, err = c.gateway.Model(r.Context(), id)
	}
	for _, judge := range c.decisions.ListModels() {
		if judge.ID == id {
			writeJSON(w, http.StatusOK, withDecisions(model, judge))
			return
		}
	}
	if c.gateway == nil {
		err = fmt.Errorf("gateway: model %q was not found", id)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, model)
}

func withDecisions(model llmprovider.Model, judge decisions.ModelInfo) llmprovider.Model {
	if model.ID == "" {
		model = llmprovider.Model{ID: judge.ID, Object: "model", OwnedBy: judge.ProviderID, ContextLength: int64(judge.ContextWindow)}
	}
	// Gateway returns a deep copy of the cached capabilities.
	if model.Capabilities == nil {
		model.Capabilities = &llmprovider.ModelCapabilities{}
	}
	model.Capabilities.Decisions = true
	return model
}
