package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/opendray/opendray-v2/internal/memory/summarizer"
)

// SummarizerWorker routes the call through the existing
// summarizer.Registry → OpenAI-compatible HTTP path.
//
// We deliberately don't share code with the gatekeeper / cleaner /
// gitactivity HTTP helpers that existed before M25 — those each
// had bespoke prompt shapes and response parsers. M25 keeps the
// Worker surface generic (system prompt + user input → text out)
// so each subsystem still owns its own prompt; this layer is just
// "make the HTTP call and hand back the content".
type SummarizerWorker struct {
	cfg Config
	reg *summarizer.Registry
}

// NewSummarizerWorker builds a worker that uses the given config's
// summarizer_id to pick a provider row. Empty SummarizerID means
// "use the registry default" (IsDefault row, falling back to
// alphabetically first enabled).
func NewSummarizerWorker(reg *summarizer.Registry, cfg Config) *SummarizerWorker {
	return &SummarizerWorker{cfg: cfg, reg: reg}
}

func (w *SummarizerWorker) Kind() WorkerKind { return WorkerSummarizer }

func (w *SummarizerWorker) Run(ctx context.Context, req Request) (Response, error) {
	row, err := w.pickProvider(ctx)
	if err != nil {
		return Response{}, fmt.Errorf("summarizer worker: pick provider: %w", err)
	}
	// Per-call model override: a caller (e.g. a curation conversation
	// pinning a specific model on this endpoint) can swap the row's
	// default model without reconfiguring the provider. Empty → row default.
	model := row.Model
	if w.cfg.Model != "" {
		model = w.cfg.Model
	}
	if row.BaseURL == "" || model == "" {
		return Response{}, errors.New("summarizer worker: provider missing base_url or model")
	}

	body := map[string]any{
		"model": model,
		"messages": []map[string]any{
			{"role": "system", "content": req.SystemPrompt},
			{"role": "user", "content": req.UserInput},
		},
		"stream": false,
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.ResponseFormatJSONSchema != "" {
		// json_schema form per LM Studio / OpenAI 2024 spec. Callers
		// hand us either a bare JSON Schema or the full envelope
		// {"name":…,"schema":…,"strict":…} (the convention every
		// task uses). UNWRAP the envelope — embedding it verbatim
		// under "schema" produced a double-wrapped non-schema that
		// strict endpoints (LM Studio) reject with 400
		// "Invalid JSON Schema".
		var schema any
		if err := json.Unmarshal([]byte(req.ResponseFormatJSONSchema), &schema); err == nil {
			name := "memory_worker_response"
			strict := true
			if env, ok := schema.(map[string]any); ok {
				if inner, hasInner := env["schema"]; hasInner {
					if n, _ := env["name"].(string); n != "" {
						name = n
					}
					if st, hasStrict := env["strict"].(bool); hasStrict {
						strict = st
					}
					schema = inner
				}
			}
			body["response_format"] = map[string]any{
				"type": "json_schema",
				"json_schema": map[string]any{
					"name":   name,
					"strict": strict,
					"schema": schema,
				},
			}
		}
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return Response{}, fmt.Errorf("summarizer worker: marshal: %w", err)
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	client := &http.Client{Timeout: timeout}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(row.BaseURL, "/")+"/chat/completions",
		bytes.NewReader(raw))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if row.APIKeyPlaintext != "" {
		httpReq.Header.Set("Authorization", "Bearer "+row.APIKeyPlaintext)
	}

	t0 := time.Now()
	res, err := client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("summarizer worker: call: %w", err)
	}
	defer res.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	dur := time.Since(t0).Milliseconds()
	if res.StatusCode/100 != 2 {
		return Response{}, fmt.Errorf("summarizer worker: HTTP %d: %s",
			res.StatusCode, truncate(string(respRaw), 300))
	}

	var envelope struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respRaw, &envelope); err != nil {
		return Response{}, fmt.Errorf("summarizer worker: parse: %w", err)
	}
	content := ""
	if len(envelope.Choices) > 0 {
		content = strings.TrimSpace(envelope.Choices[0].Message.Content)
		if content == "" {
			content = strings.TrimSpace(envelope.Choices[0].Message.ReasoningContent)
		}
	}
	content = stripThinkBlocks(content)
	return Response{
		Content:    content,
		DurationMS: dur,
		TokensIn:   envelope.Usage.PromptTokens,
		TokensOut:  envelope.Usage.CompletionTokens,
		WorkerKind: WorkerSummarizer,
		ProviderID: row.ID,
	}, nil
}

// pickProvider resolves the summarizer row to use for this call.
// Honors the per-task SummarizerID when set; otherwise picks the
// registry's default (IsDefault=true, else alphabetically first).
func (w *SummarizerWorker) pickProvider(ctx context.Context) (summarizer.ProviderRow, error) {
	if w.cfg.SummarizerID != "" {
		// Build() validates the row's config (kind / model / cipher).
		if _, err := w.reg.Build(ctx, w.cfg.SummarizerID); err != nil {
			return summarizer.ProviderRow{}, err
		}
		// Re-read through the decrypting single-row fetch —
		// ListEnabledRows never carries plaintext keys.
		row, err := w.reg.GetRow(ctx, w.cfg.SummarizerID)
		if err != nil {
			return summarizer.ProviderRow{}, err
		}
		if !row.Enabled {
			return summarizer.ProviderRow{}, fmt.Errorf("summarizer worker: configured provider %s not found / disabled", w.cfg.SummarizerID)
		}
		return row, nil
	}
	rows, err := w.reg.ListEnabledRows(ctx)
	if err != nil {
		return summarizer.ProviderRow{}, err
	}
	if len(rows) == 0 {
		return summarizer.ProviderRow{}, errors.New("summarizer worker: no enabled providers")
	}
	pick := rows[0]
	for _, r := range rows {
		if r.IsDefault {
			pick = r
			break
		}
	}
	// Build validates; the decrypting single-row fetch carries the key.
	if _, err := w.reg.Build(ctx, pick.ID); err != nil {
		return summarizer.ProviderRow{}, err
	}
	row, err := w.reg.GetRow(ctx, pick.ID)
	if err != nil {
		return summarizer.ProviderRow{}, err
	}
	return row, nil
}

// thinkBlockRe matches a leading <think>…</think> reasoning block.
// Reasoning models (MiniMax M-series, DeepSeek-R1 style) emit their
// chain-of-thought inline in content; a summarizer consumer wants only
// the answer. An unclosed tag (truncated response) drops everything —
// better an empty draft than reasoning soup in a KB page.
var thinkBlockRe = regexp.MustCompile(`(?s)^\s*<think>(?:.*?</think>|.*$)\s*`)

func stripThinkBlocks(s string) string {
	return strings.TrimSpace(thinkBlockRe.ReplaceAllString(s, ""))
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
