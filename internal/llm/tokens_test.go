package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"showmethestory/internal/config"
	"showmethestory/internal/sse"
	"testing"
)

func TestTaskTokenUsageActivityStatesAndReasoning(t *testing.T) {
	lb := sse.NewLogBroadcaster()
	defer lb.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data:{\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking step 1\"}}]}\n\n")
		fmt.Fprint(w, "data:{\"choices\":[{\"delta\":{\"reasoning\":\" step 2\"}}]}\n\n")
		fmt.Fprint(w, "data:{\"choices\":[{\"delta\":{\"content\":\"Prose output.\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	ctx, tracker := WithTaskTokens(context.Background(), lb)
	cfg := &config.APIConfig{BaseURL: srv.URL, MaxTokens: 1024}

	res, err := CallAPIStreamMessages(ctx, cfg, []Message{{Role: "user", Content: "hi"}}, nil)
	if err != nil {
		t.Fatalf("CallAPIStreamMessages error: %v", err)
	}
	if res.Content != "Prose output." {
		t.Fatalf("reasoning leaked into content: %q", res.Content)
	}
	snap := tracker.ActivitySnapshot()
	if snap["llm_state"] != "generating" {
		t.Fatalf("expected llm_state generating, got %v", snap["llm_state"])
	}
	if snap["call_count"] != 1 {
		t.Fatalf("expected call_count 1, got %v", snap["call_count"])
	}
	if snap["reasoning_chars"] != len("thinking step 1 step 2") {
		t.Fatalf("unexpected reasoning_chars: %v", snap["reasoning_chars"])
	}
	if snap["output_chars"] != len("Prose output.") {
		t.Fatalf("unexpected output_chars: %v", snap["output_chars"])
	}

	// Verify beginCall sets prefill and updateReasoning transitions to reasoning.
	tracker.beginCall([]Message{{Role: "user", Content: "next"}})
	if got := tracker.ActivitySnapshot()["llm_state"]; got != "prefill" {
		t.Fatalf("expected prefill on beginCall, got %v", got)
	}
	tracker.updateReasoning(5)
	if got := tracker.ActivitySnapshot()["llm_state"]; got != "reasoning" {
		t.Fatalf("expected reasoning after updateReasoning, got %v", got)
	}
}
