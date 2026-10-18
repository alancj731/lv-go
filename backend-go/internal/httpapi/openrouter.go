package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type openRouterModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const maxOpenRouterModelSuggestions = 8

type openRouterClient struct {
	apiKey  string
	baseURL string
	http    *http.Client
}

// normalizeOpenRouterModelID keeps canonical vendor/model IDs in storage while allowing the
// settings UI to omit OpenAI's redundant vendor prefix.
func normalizeOpenRouterModelID(value string) string {
	modelID := strings.ToLower(strings.TrimSpace(value))
	if modelID != "" && !strings.Contains(modelID, "/") {
		return "openai/" + modelID
	}
	return modelID
}

func newOpenRouterClient(apiKey string) *openRouterClient {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil
	}
	return &openRouterClient{
		apiKey: apiKey, baseURL: "https://openrouter.ai/api/v1",
		http: &http.Client{Timeout: 10 * time.Second},
	}
}

// model resolves one exact OpenRouter vendor/model identifier. A missing model is a normal
// result; authentication, throttling, malformed responses, and provider outages are errors.
func (c *openRouterClient) model(ctx context.Context, modelID string) (openRouterModel, bool, error) {
	if c == nil {
		return openRouterModel{}, false, fmt.Errorf("OpenRouter is not configured")
	}
	parts := strings.SplitN(modelID, "/", 2)
	if len(parts) != 2 {
		return openRouterModel{}, false, fmt.Errorf("invalid OpenRouter model ID")
	}
	endpoint := strings.TrimRight(c.baseURL, "/") + "/model/" +
		url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return openRouterModel{}, false, fmt.Errorf("build OpenRouter model request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := c.http.Do(req)
	if err != nil {
		return openRouterModel{}, false, fmt.Errorf("OpenRouter model request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return openRouterModel{}, false, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return openRouterModel{}, false, fmt.Errorf("OpenRouter model request returned status %d", res.StatusCode)
	}
	var payload struct {
		Data openRouterModel `json:"data"`
	}
	if err = json.NewDecoder(res.Body).Decode(&payload); err != nil || strings.TrimSpace(payload.Data.ID) == "" {
		return openRouterModel{}, false, fmt.Errorf("OpenRouter returned an invalid model response")
	}
	return payload.Data, true, nil
}

// searchModels delegates free-text matching and ranking to OpenRouter's live catalog, then
// returns only the small, non-sensitive subset needed by the settings autocomplete.
func (c *openRouterClient) searchModels(ctx context.Context, query string) ([]openRouterModel, error) {
	if c == nil {
		return nil, fmt.Errorf("OpenRouter is not configured")
	}
	endpoint, err := url.Parse(strings.TrimRight(c.baseURL, "/") + "/models")
	if err != nil {
		return nil, fmt.Errorf("build OpenRouter model search URL: %w", err)
	}
	params := endpoint.Query()
	params.Set("q", query)
	params.Set("output_modalities", "text")
	endpoint.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build OpenRouter model search request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("OpenRouter model search failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("OpenRouter model search returned status %d", res.StatusCode)
	}
	var payload struct {
		Data []openRouterModel `json:"data"`
	}
	if err = json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("OpenRouter returned an invalid model search response")
	}
	models := make([]openRouterModel, 0, min(len(payload.Data), maxOpenRouterModelSuggestions))
	for _, model := range payload.Data {
		model.ID = strings.ToLower(strings.TrimSpace(model.ID))
		model.Name = strings.TrimSpace(model.Name)
		if !openRouterModelPattern.MatchString(model.ID) {
			continue
		}
		if model.Name == "" {
			model.Name = model.ID
		}
		models = append(models, model)
		if len(models) == maxOpenRouterModelSuggestions {
			break
		}
	}
	return models, nil
}

func (s *Server) searchOpenRouterModels(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) < 2 || len(query) > 100 {
		fail(w, 422, "validation_error", "model search is invalid", map[string]string{
			"q": "must be between 2 and 100 characters",
		})
		return
	}
	models, err := s.openRouter.searchModels(r.Context(), query)
	if err != nil {
		s.log.Warn("OpenRouter model search unavailable", "error", err)
		fail(w, 503, "model_search_unavailable", "model search is temporarily unavailable", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"models": models})
}

func (s *Server) verifyOpenRouterModel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LLMModel string `json:"llm_model"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	modelID := normalizeOpenRouterModelID(in.LLMModel)
	if len(modelID) < 3 || len(modelID) > 200 || !openRouterModelPattern.MatchString(modelID) {
		fail(w, 422, "validation_error", "model is invalid", map[string]string{
			"llm_model": "must be a model name or an OpenRouter vendor/model ID",
		})
		return
	}
	model, found, err := s.openRouter.model(r.Context(), modelID)
	if err != nil {
		s.log.Warn("OpenRouter model verification unavailable", "error", err)
		fail(w, 503, "model_verification_unavailable", "model verification is temporarily unavailable", nil)
		return
	}
	writeJSON(w, 200, map[string]any{
		"valid": found, "model": modelID, "resolved_model": model.ID, "display_name": model.Name,
	})
}
