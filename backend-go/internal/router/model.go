package router

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"researchai/internal/config"
	"researchai/internal/service"
	"strings"
	"time"
)

var ErrTemporary = errors.New("temporary model failure")

// Completer extends service.ModelRouter with non-streaming structured completion for Member 2/4/5 workflows.
type Completer interface {
	Complete(ctx context.Context, tier, side, systemPrompt, userPrompt string) (string, *service.Usage, error)
}

type Channel struct {
	Config config.Config
	HTTP   *http.Client
}

func (ch Channel) httpClient() *http.Client {
	if ch.HTTP != nil {
		return ch.HTTP
	}
	return http.DefaultClient
}

func (ch Channel) endpoint(tier, side string) (config.Endpoint, int) {
	pair := ch.Config.Router.Tiers[tier]
	if side == "backup" {
		sec := ch.Config.Router.Backup
		if sec <= 0 {
			sec = 30
		}
		return pair.Backup, sec
	}
	sec := ch.Config.Router.Primary
	if sec <= 0 {
		sec = 25
	}
	return pair.Primary, sec
}

const defaultQASystemPrompt = "仅使用本次授权资料作答。引用保留提供的锚点。没有资料时说明依据不足。"

// Stream owns a first-token deadline and a separate deadline between body fragments.
func (ch Channel) Stream(ctx context.Context, tier, side, prompt string, delta func(string) error) (*service.Usage, error) {
	return ch.StreamWithSystem(ctx, tier, side, defaultQASystemPrompt, prompt, delta)
}

// StreamWithSystem streams an OpenAI-compatible chat completion using a custom system prompt
// and keeps the timer alive while reasoning models (such as deepseek-reasoner) emit reasoning_content.
func (ch Channel) StreamWithSystem(ctx context.Context, tier, side, systemPrompt, prompt string, delta func(string) error) (*service.Usage, error) {
	if ch.Config.Router.Mode == "mock" {
		return mockStream(prompt, delta)
	}
	pair := ch.Config.Router.Tiers[tier]
	ep := pair.Primary
	if side == "backup" {
		ep = pair.Backup
	}
	return ch.streamEndpoint(ctx, ep, side, systemPrompt, prompt, delta)
}

// StreamForModel returns the endpoint actually used so logs and cost reflect that attempt.
func (ch Channel) StreamForModel(ctx context.Context, modelID, tier, side, systemPrompt, prompt string, delta func(string) error) (*service.Usage, config.Endpoint, bool, error) {
	id := strings.ToLower(strings.TrimSpace(modelID))
	endpoint, live := resolveLiveEndpoint(ch.Config, id, tier)
	if !live {
		_, known := lookupModelProfile(id)
		_, registered := ch.Config.Router.Models[id]
		if side == "primary" && ch.Config.Profile != "production" && (id == "" || known || registered) {
			if id == "" && tier == "reasoning" {
				id = "deepseek-reasoner"
			}
			usage, simulatedModel, err := StreamSimulatedChat(ctx, id, systemPrompt, prompt, delta)
			return usage, config.Endpoint{Provider: "mock_llm", Model: simulatedModel}, true, err
		}
		return nil, config.Endpoint{}, false, errors.New("selected model unavailable")
	}
	if side == "backup" {
		pair := ch.Config.Router.Tiers[tier]
		backup := pair.Backup
		if sameModelTarget(backup, endpoint) {
			backup = pair.Primary
		}
		if !backup.Configured() || sameModelTarget(backup, endpoint) {
			return nil, config.Endpoint{}, false, errors.New("backup model unavailable")
		}
		endpoint = backup
	}
	usage, err := ch.streamEndpoint(ctx, endpoint, side, systemPrompt, prompt, delta)
	return usage, endpoint, false, err
}

func sameModelTarget(a, b config.Endpoint) bool {
	return a.Model == b.Model && a.Key == b.Key && strings.TrimRight(a.BaseURL, "/") == strings.TrimRight(b.BaseURL, "/")
}

func (ch Channel) streamEndpoint(ctx context.Context, e config.Endpoint, side, systemPrompt, prompt string, delta func(string) error) (*service.Usage, error) {
	if !e.Configured() {
		return nil, errors.New("model endpoint unavailable")
	}
	seconds := ch.Config.Router.Primary
	if side == "backup" {
		seconds = ch.Config.Router.Backup
	}
	if seconds <= 0 {
		seconds = 25
	}
	idleSeconds := ch.Config.Router.Idle
	if idleSeconds <= 0 {
		idleSeconds = 30
	}
	lowerModel := strings.ToLower(e.Model)
	if (strings.Contains(lowerModel, "reasoner") || strings.Contains(lowerModel, "flash") || strings.Contains(lowerModel, "r1") || strings.Contains(lowerModel, "v4")) && seconds < 60 {
		seconds = 60
	}
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = defaultQASystemPrompt
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(time.Duration(seconds)*time.Second, cancel)
	defer timer.Stop()

	body, err := json.Marshal(map[string]any{
		"model":          e.Model,
		"stream":         true,
		"stream_options": map[string]bool{"include_usage": true},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": prompt},
		},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(streamCtx, "POST", strings.TrimRight(e.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.Key)

	res, err := ch.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: transport", ErrTemporary)
	}
	defer res.Body.Close()

	if res.StatusCode == 429 || res.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrTemporary, res.StatusCode)
	}
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("model HTTP %d", res.StatusCode)
	}

	scan := bufio.NewScanner(res.Body)
	scan.Buffer(make([]byte, 4096), 2<<20)
	var usage *service.Usage
	emitted := false
	finished := false
	var incompleteErr error
	for scan.Scan() {
		line := scan.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			if incompleteErr != nil {
				return usage, incompleteErr
			}
			if !emitted {
				return usage, ErrTemporary
			}
			return usage, nil
		}
		var chunk struct {
			Choices []struct {
				FinishReason *string `json:"finish_reason"`
				Delta        struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				In  int `json:"prompt_tokens"`
				Out int `json:"completion_tokens"`
			} `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			if incompleteErr != nil {
				return usage, incompleteErr
			}
			return usage, fmt.Errorf("%w: invalid stream JSON", ErrTemporary)
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			if incompleteErr != nil {
				return usage, incompleteErr
			}
			return usage, fmt.Errorf("%w: provider stream error", ErrTemporary)
		}
		if chunk.Usage != nil {
			usage = &service.Usage{In: chunk.Usage.In, Out: chunk.Usage.Out}
		}
		if incompleteErr != nil {
			// Keep draining provider accounting packets under the existing idle/budget timeout.
			// Never append further text or clear the incomplete-output failure.
			continue
		}
		if len(chunk.Choices) > 0 {
			d := chunk.Choices[0].Delta
			if d.ReasoningContent != "" {
				timer.Reset(time.Duration(idleSeconds) * time.Second)
			}
			if d.Content != "" {
				emitted = true
				timer.Reset(time.Duration(idleSeconds) * time.Second)
				if err := delta(d.Content); err != nil {
					return usage, err
				}
			}
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].FinishReason != nil {
			reason := *chunk.Choices[0].FinishReason
			if reason == "length" || reason == "content_filter" {
				incompleteErr = fmt.Errorf("model output incomplete: %s", reason)
				timer.Reset(time.Duration(idleSeconds) * time.Second)
				continue
			}
			finished = reason == "stop"
		}
	}
	if ctx.Err() != nil {
		return usage, ctx.Err()
	}
	if incompleteErr != nil {
		return usage, incompleteErr
	}
	if scan.Err() != nil {
		return usage, fmt.Errorf("%w: stream read: %v", ErrTemporary, scan.Err())
	}
	// Some compatible providers end with finish_reason=stop and close without [DONE].
	// Only an explicit terminal marker permits success; a partial EOF stays a failure.
	if finished && emitted {
		return usage, nil
	}
	return usage, fmt.Errorf("%w: %v", ErrTemporary, io.ErrUnexpectedEOF)
}

// Complete performs a non-streaming OpenAI-compatible chat completion for scoring, extraction, ranking, and simulation.
func (ch Channel) Complete(ctx context.Context, tier, side, systemPrompt, userPrompt string) (string, *service.Usage, error) {
	if ch.Config.Router.Mode == "mock" {
		var out strings.Builder
		usage, err := mockStream(userPrompt, func(s string) error {
			out.WriteString(s)
			return nil
		})
		return out.String(), usage, err
	}
	e, seconds := ch.endpoint(tier, side)
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()

	body, err := json.Marshal(map[string]any{
		"model":  e.Model,
		"stream": false,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	})
	if err != nil {
		return "", nil, err
	}
	req, err := http.NewRequestWithContext(reqCtx, "POST", strings.TrimRight(e.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.Key)

	res, err := ch.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		return "", nil, fmt.Errorf("%w: transport", ErrTemporary)
	}
	defer res.Body.Close()

	if res.StatusCode == 429 || res.StatusCode >= 500 {
		return "", nil, fmt.Errorf("%w: HTTP %d", ErrTemporary, res.StatusCode)
	}
	if res.StatusCode/100 != 2 {
		return "", nil, fmt.Errorf("model HTTP %d", res.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			In  int `json:"prompt_tokens"`
			Out int `json:"completion_tokens"`
		} `json:"usage"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil || (len(parsed.Error) > 0 && string(parsed.Error) != "null") || len(parsed.Choices) == 0 {
		return "", nil, fmt.Errorf("%w: invalid response", ErrTemporary)
	}
	var usage *service.Usage
	if parsed.Usage != nil {
		usage = &service.Usage{In: parsed.Usage.In, Out: parsed.Usage.Out}
	}
	return parsed.Choices[0].Message.Content, usage, nil
}

func mockStream(prompt string, delta func(string) error) (*service.Usage, error) {
	if err := delta("【模拟回答】"); err != nil {
		return nil, err
	}
	line, _, _ := strings.Cut(prompt, "\n")
	if err := delta("课题内可核对的依据：" + line); err != nil {
		return nil, err
	}
	return nil, nil
}
