package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenRouterModelVerification(t *testing.T) {
	client := &openRouterClient{
		apiKey: "secret-key", baseURL: "https://openrouter.test/api/v1",
		http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.EscapedPath() != "/api/v1/model/openai/gpt-4.1-mini" {
				t.Fatalf("path = %q", r.URL.EscapedPath())
			}
			if r.Header.Get("Authorization") != "Bearer secret-key" {
				t.Fatalf("authorization header was not set")
			}
			return &http.Response{
				StatusCode: 200,
				Body: io.NopCloser(strings.NewReader(
					`{"data":{"id":"openai/gpt-4.1-mini","name":"GPT-4.1 Mini"}}`,
				)),
				Header: make(http.Header),
			}, nil
		})},
	}

	model, found, err := client.model(context.Background(), "openai/gpt-4.1-mini")
	if err != nil || !found {
		t.Fatalf("model lookup failed: found=%v err=%v", found, err)
	}
	if model.ID != "openai/gpt-4.1-mini" || model.Name != "GPT-4.1 Mini" {
		t.Fatalf("unexpected model: %+v", model)
	}
}

func TestNormalizeOpenRouterModelID(t *testing.T) {
	for _, test := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "short OpenAI model", input: " GPT-4.1-Mini ", want: "openai/gpt-4.1-mini"},
		{name: "canonical OpenAI model", input: "openai/gpt-4.1-mini", want: "openai/gpt-4.1-mini"},
		{name: "other OpenRouter vendor", input: "DeepSeek/DeepSeek-Chat", want: "deepseek/deepseek-chat"},
		{name: "empty", input: "  ", want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeOpenRouterModelID(test.input); got != test.want {
				t.Fatalf("normalizeOpenRouterModelID(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestVerifyOpenRouterModelAcceptsShortOpenAIName(t *testing.T) {
	client := &openRouterClient{
		apiKey: "secret-key", baseURL: "https://openrouter.test/api/v1",
		http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.EscapedPath() != "/api/v1/model/openai/gpt-4.1-mini" {
				t.Fatalf("path = %q", r.URL.EscapedPath())
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(
					`{"data":{"id":"openai/gpt-4.1-mini","name":"GPT-4.1 Mini"}}`,
				)),
				Header: make(http.Header),
			}, nil
		})},
	}
	server := &Server{openRouter: client, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/settings/verify-model", strings.NewReader(
		`{"llm_model":"gpt-4.1-mini"}`,
	))
	recorder := httptest.NewRecorder()

	server.verifyOpenRouterModel(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"resolved_model":"openai/gpt-4.1-mini"`) {
		t.Fatalf("response did not contain canonical model ID: %s", recorder.Body.String())
	}
}

func TestOpenRouterModelSearch(t *testing.T) {
	client := &openRouterClient{
		apiKey: "secret-key", baseURL: "https://openrouter.test/api/v1",
		http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.EscapedPath() != "/api/v1/models" {
				t.Fatalf("path = %q", r.URL.EscapedPath())
			}
			if got := r.URL.Query().Get("q"); got != "gpt mini" {
				t.Fatalf("q = %q", got)
			}
			if got := r.URL.Query().Get("output_modalities"); got != "text" {
				t.Fatalf("output_modalities = %q", got)
			}
			if r.Header.Get("Authorization") != "Bearer secret-key" {
				t.Fatalf("authorization header was not set")
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(`{"data":[
					{"id":"OpenAI/GPT-4.1-Mini","name":"GPT-4.1 Mini"},
					{"id":"invalid model","name":"Invalid"},
					{"id":"openai/gpt-4o-mini","name":""}
				]}`)),
				Header: make(http.Header),
			}, nil
		})},
	}

	models, err := client.searchModels(context.Background(), "gpt mini")
	if err != nil {
		t.Fatalf("model search failed: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v", models)
	}
	if models[0].ID != "openai/gpt-4.1-mini" || models[0].Name != "GPT-4.1 Mini" {
		t.Fatalf("first model = %+v", models[0])
	}
	if models[1].Name != models[1].ID {
		t.Fatalf("empty display name did not fall back to ID: %+v", models[1])
	}
}

func TestSearchOpenRouterModelsValidatesQuery(t *testing.T) {
	server := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/settings/models?q=g", nil)
	recorder := httptest.NewRecorder()

	server.searchOpenRouterModels(recorder, req)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnprocessableEntity)
	}
}

func TestVerifyOpenRouterModelRouteRequiresAdmin(t *testing.T) {
	server := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodPost, path: "/v1/admin/settings/verify-model", body: `{"llm_model":"openai/gpt-4.1-mini"}`},
		{method: http.MethodGet, path: "/v1/admin/settings/models?q=gpt", body: ""},
	} {
		req := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		req = req.WithContext(context.WithValue(req.Context(), identityKey{}, requestIdentity{}))
		recorder := httptest.NewRecorder()

		server.publicMux().ServeHTTP(recorder, req)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("%s %s status = %d, want %d", test.method, test.path, recorder.Code, http.StatusForbidden)
		}
	}
}

func TestOpenRouterModelVerificationDistinguishesMissingAndUnavailable(t *testing.T) {
	for _, test := range []struct {
		name      string
		status    int
		wantFound bool
		wantError bool
	}{
		{name: "missing", status: http.StatusNotFound},
		{name: "rate limited", status: http.StatusTooManyRequests, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &openRouterClient{
				apiKey: "secret-key", baseURL: "https://openrouter.test/api/v1",
				http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: test.status, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header),
					}, nil
				})},
			}
			_, found, err := client.model(context.Background(), "openai/missing")
			if found != test.wantFound || (err != nil) != test.wantError {
				t.Fatalf("found=%v err=%v", found, err)
			}
		})
	}
}
