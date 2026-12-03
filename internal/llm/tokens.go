package llm

import (
	"context"
	"showmethestory/internal/sse"
	"sync"
	"time"
	"unicode/utf8"
)

type taskTokenCtxKey struct{}

// EstimateTokensFromRunes is the shared rune→token estimate (~1.5 tokens per
// rune) used when the API returns no usage data.
func EstimateTokensFromRunes(runes int) int {
	return int(float64(runes) * 1.5)
}

const (
	tokenEmitInterval    = 2 * time.Second
	activityEmitInterval = 600 * time.Millisecond
)

// TaskTokenUsage accumulates prompt/completion tokens and live activity for one async task.
type TaskTokenUsage struct {
	mu sync.Mutex

	committedPrompt     int
	committedCompletion int
	pendingPrompt       int
	pendingCompletion   int

	llmState              string
	startedAt             time.Time
	lastActivity          time.Time
	callCount             int
	currentOutputChars    int
	currentReasoningChars int

	logger   *sse.LogBroadcaster
	lastEmit time.Time
}

func newTaskTokenUsage(logger *sse.LogBroadcaster) *TaskTokenUsage {
	now := time.Now()
	return &TaskTokenUsage{
		logger:       logger,
		llmState:     "idle",
		startedAt:    now,
		lastActivity: now,
	}
}

func WithTaskTokens(ctx context.Context, logger *sse.LogBroadcaster) (context.Context, *TaskTokenUsage) {
	usage := newTaskTokenUsage(logger)
	return context.WithValue(ctx, taskTokenCtxKey{}, usage), usage
}

func TaskTokensFromContext(ctx context.Context) *TaskTokenUsage {
	if ctx == nil {
		return nil
	}
	usage, _ := ctx.Value(taskTokenCtxKey{}).(*TaskTokenUsage)
	return usage
}

func countMessageRunes(messages []Message) int {
	n := 0
	for _, m := range messages {
		n += utf8.RuneCountInString(m.Content)
	}
	return n
}

func (t *TaskTokenUsage) beginCall(messages []Message) {
	if t == nil {
		return
	}
	t.mu.Lock()
	now := time.Now()
	t.pendingPrompt = EstimateTokensFromRunes(countMessageRunes(messages))
	t.pendingCompletion = 0
	t.callCount++
	t.llmState = "prefill"
	t.currentOutputChars = 0
	t.currentReasoningChars = 0
	t.lastActivity = now
	t.mu.Unlock()
	t.maybeEmit(true)
}

func (t *TaskTokenUsage) updateReasoning(deltaRunes int) {
	if t == nil || deltaRunes <= 0 {
		return
	}
	t.mu.Lock()
	t.llmState = "reasoning"
	t.currentReasoningChars += deltaRunes
	t.lastActivity = time.Now()
	t.mu.Unlock()
	t.maybeEmit(false)
}

func (t *TaskTokenUsage) updateStreamContent(content string) {
	if t == nil {
		return
	}
	runes := utf8.RuneCountInString(content)
	t.mu.Lock()
	t.pendingCompletion = EstimateTokensFromRunes(runes)
	t.llmState = "generating"
	t.currentOutputChars = runes
	t.lastActivity = time.Now()
	t.mu.Unlock()
	t.maybeEmit(false)
}

func (t *TaskTokenUsage) finishCall(promptTokens, completionTokens int, hasUsage bool, messages []Message, output string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if hasUsage {
		t.committedPrompt += promptTokens
		t.committedCompletion += completionTokens
	} else {
		t.committedPrompt += EstimateTokensFromRunes(countMessageRunes(messages))
		t.committedCompletion += EstimateTokensFromRunes(utf8.RuneCountInString(output))
	}
	t.pendingPrompt = 0
	t.pendingCompletion = 0
	t.lastActivity = time.Now()
	t.mu.Unlock()
	t.maybeEmit(true)
}

func (t *TaskTokenUsage) Snapshot() (prompt, completion int) {
	if t == nil {
		return 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.committedPrompt + t.pendingPrompt, t.committedCompletion + t.pendingCompletion
}

// ActivitySnapshot returns the current live LLM call state and activity counters.
func (t *TaskTokenUsage) ActivitySnapshot() map[string]any {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activityPayloadLocked()
}

func (t *TaskTokenUsage) activityPayloadLocked() map[string]any {
	return map[string]any{
		"llm_state":         t.llmState,
		"started_at_ms":     t.startedAt.UnixMilli(),
		"last_activity_ms":  t.lastActivity.UnixMilli(),
		"call_count":        t.callCount,
		"output_chars":      t.currentOutputChars,
		"reasoning_chars":   t.currentReasoningChars,
		"prompt_tokens":     t.committedPrompt + t.pendingPrompt,
		"completion_tokens": t.committedCompletion + t.pendingCompletion,
	}
}

func (t *TaskTokenUsage) maybeEmit(force bool) {
	if t == nil || t.logger == nil {
		return
	}
	t.mu.Lock()
	now := time.Now()
	if !force && !t.lastEmit.IsZero() && now.Sub(t.lastEmit) < activityEmitInterval {
		t.mu.Unlock()
		return
	}
	prompt := t.committedPrompt + t.pendingPrompt
	completion := t.committedCompletion + t.pendingCompletion
	activity := t.activityPayloadLocked()
	t.lastEmit = now
	t.mu.Unlock()
	t.logger.TokenUsage(prompt, completion)
	t.logger.Emit("task_activity", activity)
}
