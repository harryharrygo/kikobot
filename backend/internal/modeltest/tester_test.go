package modeltest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeNormalizesBareOriginAndRejectsHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": "OK"}},
				},
			})
		case "/bad/chat/completions":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html><body>SPA</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Bare origin without /v1 should auto-append /v1 and succeed.
	res := Probe(context.Background(), ProbeRequest{
		Protocol: "chat_completions",
		BaseURL:  srv.URL,
		ModelID:  "demo",
		APIKey:   "sk-test",
	})
	if !res.OK || res.Reply != "OK" {
		t.Fatalf("expected bare-origin probe OK, got %+v", res)
	}

	// Non-JSON HTML 200 response must fail validation instead of false positive.
	bad := Probe(context.Background(), ProbeRequest{
		Protocol: "chat_completions",
		BaseURL:  srv.URL + "/bad",
		ModelID:  "demo",
		APIKey:   "sk-test",
	})
	if bad.OK {
		t.Fatalf("expected HTML 200 response to fail probe, got %+v", bad)
	}
}
