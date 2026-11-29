package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestProviderReasoningRequests(t *testing.T) {
	for _, name := range []string{"anthropic", "gemini", "ollama"} {
		for _, stream := range []bool{false, true} {
			for _, effort := range []string{"", "high"} {
				t.Run(fmt.Sprintf("%s/stream=%t/effort=%s", name, stream, effort), func(t *testing.T) {
					called := false
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						called = true
						var body map[string]json.RawMessage
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							t.Error(err)
						}
						key := "reasoning_effort"
						if name == "anthropic" {
							key = "output_config"
							if _, ok := body["reasoning_effort"]; ok {
								t.Error("sent OpenAI effort field to Anthropic")
							}
						}
						if effort == "" {
							if _, ok := body[key]; ok {
								t.Error("default effort should be omitted")
							}
						} else if name == "anthropic" {
							var output struct{ Effort string }
							if err := json.Unmarshal(body[key], &output); err != nil || output.Effort != effort {
								t.Errorf("output_config = %s, error = %v", body[key], err)
							}
						} else if string(body[key]) != `"high"` {
							t.Errorf("reasoning_effort = %s", body[key])
						}
						if stream {
							w.Header().Set("Content-Type", "text/event-stream")
							if name == "anthropic" {
								fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
							} else {
								fmt.Fprint(w, "data: [DONE]\n\n")
							}
						} else if name == "anthropic" {
							fmt.Fprint(w, `{"content":[{"type":"text","text":"ok"}]}`)
						} else {
							fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
						}
					}))
					defer server.Close()
					var provider Provider
					switch name {
					case "anthropic":
						client := NewClient("key", "model")
						client.baseURL = server.URL
						provider = client
					case "gemini":
						client := NewGeminiClient("key", "model")
						client.baseURL = server.URL
						provider = client
					case "ollama":
						provider = NewOllamaClient("model", server.URL)
					}
					req := CompletionRequest{ReasoningEffort: effort, Messages: []Message{{Role: "user", Content: "hi"}}}
					if stream {
						ch, err := provider.Stream(context.Background(), req)
						if err != nil {
							t.Fatal(err)
						}
						for chunk := range ch {
							if chunk.Type == "error" {
								t.Fatal(chunk.Error)
							}
						}
					} else if _, err := provider.Complete(context.Background(), req); err != nil {
						t.Fatal(err)
					}
					if !called {
						t.Fatal("provider was not called")
					}
				})
			}
		}
	}
}

func TestGeminiModelReasoningEfforts(t *testing.T) {
	cases := []struct {
		model   string
		efforts []string
	}{
		{"gemini-2.5-flash", []string{"", "none", "low", "medium", "high"}},
		{"gemini-2.5-pro", []string{"", "low", "medium", "high"}},
		{"gemini-3-pro-preview", []string{"", "low", "high"}},
		{"gemini-3-flash-preview", []string{"", "minimal", "low", "medium", "high"}},
		{"gemini-3.1-pro-preview", []string{"", "low", "medium", "high"}},
		{"gemini-3.1-flash-lite", []string{"", "minimal", "low", "medium", "high"}},
		{"gemini-4-hydrogen", []string{"", "low", "medium", "high", "xhigh"}},
		{"gemini-2.5-flash-image", nil},
		{"gemini-3.1-flash-lite-image", nil},
		{"embedding-model", nil},
		{"unknown-future-model", nil},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var models []map[string]string
		for _, tc := range cases {
			models = append(models, map[string]string{"name": "models/" + tc.model})
		}
		json.NewEncoder(w).Encode(map[string]any{"models": models})
	}))
	defer server.Close()
	client := NewGeminiClient("key", "")
	client.modelsURL = server.URL
	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != len(cases) {
		t.Fatalf("got %d models, want %d", len(models), len(cases))
	}
	for i, tc := range cases {
		var efforts []string
		for _, option := range models[i].SupportedReasoningEfforts {
			efforts = append(efforts, option.Effort)
		}
		if !reflect.DeepEqual(efforts, tc.efforts) {
			t.Errorf("%s efforts = %v, want %v", tc.model, efforts, tc.efforts)
		}
	}
}

func TestOllamaReasoningMetadata(t *testing.T) {
	for _, tc := range []struct {
		metadata      string
		efforts       []string
		defaultEffort string
		wantError     bool
	}{
		{`{}`, nil, "", false},
		{`{"thinking":{"values":[false],"default":false}}`, nil, "", false},
		{`{"thinking":{"values":[false,true],"default":true}}`, []string{"none", "high"}, "high", false},
		{`{"thinking":{"values":["low","custom"],"default":"custom"}}`, []string{"low", "custom"}, "custom", false},
		{`{"thinking":{"values":[123]}}`, nil, "", true},
		{`invalid`, nil, "", true},
	} {
		t.Run(tc.metadata, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, tc.metadata)
			}))
			defer server.Close()
			client := NewOllamaClient("model", server.URL)
			model := ModelInfo{ID: "model"}
			err := client.loadReasoningEfforts(context.Background(), &model)
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, wantError = %t", err, tc.wantError)
			}
			var efforts []string
			for _, option := range model.SupportedReasoningEfforts {
				efforts = append(efforts, option.Effort)
			}
			if !reflect.DeepEqual(efforts, tc.efforts) || model.DefaultReasoningEffort != tc.defaultEffort {
				t.Fatalf("thinking controls = %+v", model)
			}
		})
	}
}
