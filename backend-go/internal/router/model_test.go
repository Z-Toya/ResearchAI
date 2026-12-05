package router

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"researchai/internal/config"
	"testing"
)

func TestOpenAIStream(t *testing.T) {
	for _, tc := range []struct {
		name, body         string
		status             int
		wantUsage, wantErr bool
	}{
		{"complete", "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n", 200, true, false},
		{"reasoner_thinking", "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking...\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n", 200, true, false},
		{"unreported", "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: [DONE]\n\n", 200, false, false},
		{"interrupted", "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\n", 200, false, true},
		{"null error", "data: {\"error\":null,\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: [DONE]\n\n", 200, false, false},
		{"stop without sentinel", "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":2}}\n\n", 200, true, false},
		{"empty heartbeat", "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: \n\ndata: [DONE]\n\n", 200, false, false},
		{"malformed after content", "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {bad}\n\n", 200, false, true},
		{"throttled", "", 429, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
					t.Error("provider request mismatch")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer svc.Close()
			var c config.Config
			c.Router.Mode = "live"
			c.Router.Primary = 2
			c.Router.Idle = 2
			c.Router.Tiers = map[string]config.Pair{"light": {Primary: config.Endpoint{BaseURL: svc.URL + "/v1", Key: "test", Model: "stream-test"}}}
			ch := Channel{Config: c, HTTP: svc.Client()}
			text := ""
			usage, e := ch.Stream(context.Background(), "light", "primary", "question", func(s string) error { text += s; return nil })
			if errors.Is(e, ErrTemporary) != tc.wantErr || (usage != nil) != tc.wantUsage {
				t.Fatalf("usage %v error %v", usage, e)
			}
			if tc.status == 200 && text != "answer" {
				t.Fatal(text)
			}
		})
	}
}

func TestOpenAIComplete(t *testing.T) {
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("provider request mismatch")
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"structured ok"}}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`))
	}))
	defer svc.Close()

	var c config.Config
	c.Router.Mode = "live"
	c.Router.Primary = 2
	c.Router.Tiers = map[string]config.Pair{
		"light": {Primary: config.Endpoint{BaseURL: svc.URL + "/v1", Key: "test", Model: "complete-test"}},
	}
	ch := Channel{Config: c, HTTP: svc.Client()}
	text, usage, err := ch.Complete(context.Background(), "light", "primary", "sys", "user")
	if err != nil || text != "structured ok" || usage == nil || usage.In != 12 || usage.Out != 5 {
		t.Fatalf("text=%q usage=%+v err=%v", text, usage, err)
	}
}

func TestOpenAIStreamDoesNotLeakUpstreamErrorBody(t *testing.T) {
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"internal upstream token or provider detail"}}`))
	}))
	defer svc.Close()
	var c config.Config
	c.Router.Mode = "live"
	c.Router.Primary = 2
	c.Router.Idle = 2
	c.Router.Tiers = map[string]config.Pair{"light": {Primary: config.Endpoint{BaseURL: svc.URL + "/v1", Key: "test", Model: "stream-test"}}}
	ch := Channel{Config: c, HTTP: svc.Client()}
	_, err := ch.Stream(context.Background(), "light", "primary", "question", func(string) error { return nil })
	if err == nil || err.Error() != "model HTTP 400" {
		t.Fatalf("expected sanitized HTTP status error, got %v", err)
	}
}
