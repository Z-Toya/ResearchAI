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

const defaultQASystemPrompt = "你是 ResearchAI 科研与通用智能助手，需遵循以下准则：\n1. 通用问题（数学计算、编程代码、算法与概念解释、学术写作、日常交流等）：直接运用通用知识准确作答，不得因为课题未上传文献或未命中检索片段而拒答或回复“依据不足”。\n2. 课题资料相关问题（涉及本课题已上传论文的具体结论/页码、特定实验批次如 E01/E02/E03 的实测指标、研究笔记或课题记录）：必须严格依据本轮提供的课题资料作答，并原样保留引用锚点（如 [[paper:...|...]]、[[exp:...|...]]、[[note:...|...]]），严禁编造论文标题、页码或实验数值。若用户询问本课题某项具体实验/文献记录而本轮资料中确实缺失，请明确指出缺少哪项课题记录，随后可补充通用的分析思路或实验设计建议。\n3. 混合型问题：允许结合本课题核验资料（附锚点）与通用学科知识综合作答，并清晰区分课题实测事实与一般性原理/建议。"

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
	usage, _, err := ch.streamEndpointWithHistory(ctx, ep, side, systemPrompt, nil, prompt, nil, delta)
	return usage, err
}

// StreamChat dispatches a multi-turn chat stream with optional explicit model override and keepalive callback.
func (ch Channel) StreamChat(
	ctx context.Context,
	modelID, tier, side, systemPrompt string,
	history []ChatMessage,
	prompt string,
	onKeepAlive func(),
	delta func(string) error,
) (*service.Usage, config.Endpoint, bool, error) {
	id := strings.TrimSpace(modelID)
	if ch.Config.Router.Mode == "mock" {
		if id != "" {
			usage, simModel, err := StreamSimulatedChat(ctx, id, systemPrompt, prompt, delta)
			return usage, config.Endpoint{Provider: "mock_llm", Model: simModel}, true, err
		}
		usage, err := mockStream(prompt, delta)
		ep := ch.Config.Router.Tiers[tier].Primary
		if side == "backup" {
			ep = ch.Config.Router.Tiers[tier].Backup
		}
		if ep.Model == "" {
			ep.Model = "mock-" + tier
		}
		if ep.Provider == "" {
			ep.Provider = "mock"
		}
		return usage, ep, true, err
	}
	var endpoint config.Endpoint
	if id != "" {
		resolved, ok := resolveLiveEndpoint(ch.Config, id, tier)
		if !ok {
			return nil, config.Endpoint{}, false, errors.New("selected model unavailable")
		}
		if side == "backup" {
			pair := ch.Config.Router.Tiers[tier]
			backup := pair.Backup
			if sameModelTarget(backup, resolved) {
				backup = pair.Primary
			}
			if !backup.Configured() || sameModelTarget(backup, resolved) {
				return nil, config.Endpoint{}, false, errors.New("backup model unavailable")
			}
			endpoint = backup
		} else {
			endpoint = resolved
		}
	} else {
		pair := ch.Config.Router.Tiers[tier]
		endpoint = pair.Primary
		if side == "backup" {
			endpoint = pair.Backup
		}
	}
	usage, upstreamModel, err := ch.streamEndpointWithHistory(ctx, endpoint, side, systemPrompt, history, prompt, onKeepAlive, delta)
	if strings.TrimSpace(upstreamModel) != "" && endpoint.Model == "" {
		endpoint.Model = strings.TrimSpace(upstreamModel)
	}
	return usage, endpoint, false, err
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
	usage, _, err := ch.streamEndpointWithHistory(ctx, e, side, systemPrompt, nil, prompt, nil, delta)
	return usage, err
}

func (ch Channel) streamEndpointWithHistory(
	ctx context.Context,
	e config.Endpoint,
	side, systemPrompt string,
	history []ChatMessage,
	prompt string,
	onKeepAlive func(),
	delta func(string) error,
) (*service.Usage, string, error) {
	if !e.Configured() {
		return nil, "", errors.New("model endpoint unavailable")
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

	msgs := make([]ChatMessage, 0, len(history)+2)
	msgs = append(msgs, ChatMessage{Role: "system", Content: systemPrompt})
	for _, h := range history {
		role := strings.TrimSpace(h.Role)
		text := strings.TrimSpace(h.Content)
		if (role == "user" || role == "assistant") && text != "" {
			msgs = append(msgs, ChatMessage{Role: role, Content: text})
		}
	}
	msgs = append(msgs, ChatMessage{Role: "user", Content: prompt})

	body, err := json.Marshal(map[string]any{
		"model":          e.Model,
		"stream":         true,
		"stream_options": map[string]bool{"include_usage": true},
		"messages":       msgs,
	})
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(streamCtx, "POST", strings.TrimRight(e.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.Key)

	res, err := ch.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, e.Model, ctx.Err()
		}
		return nil, e.Model, fmt.Errorf("%w: transport", ErrTemporary)
	}
	defer res.Body.Close()

	if res.StatusCode == 429 || res.StatusCode >= 500 {
		return nil, e.Model, fmt.Errorf("%w: HTTP %d", ErrTemporary, res.StatusCode)
	}
	if res.StatusCode/100 != 2 {
		return nil, e.Model, fmt.Errorf("model HTTP %d", res.StatusCode)
	}

	scan := bufio.NewScanner(res.Body)
	scan.Buffer(make([]byte, 4096), 2<<20)
	var usage *service.Usage
	upstreamModel := e.Model
	emitted := false
	finished := false
	lastKeepAlive := time.Now()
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
				return usage, upstreamModel, incompleteErr
			}
			if !emitted {
				return usage, upstreamModel, ErrTemporary
			}
			return usage, upstreamModel, nil
		}
		var chunk struct {
			Model   string `json:"model"`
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
				return usage, upstreamModel, incompleteErr
			}
			return usage, upstreamModel, fmt.Errorf("%w: invalid stream JSON", ErrTemporary)
		}
		if strings.TrimSpace(chunk.Model) != "" {
			upstreamModel = strings.TrimSpace(chunk.Model)
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			if incompleteErr != nil {
				return usage, upstreamModel, incompleteErr
			}
			return usage, upstreamModel, fmt.Errorf("%w: provider stream error", ErrTemporary)
		}
		if chunk.Usage != nil {
			usage = &service.Usage{In: chunk.Usage.In, Out: chunk.Usage.Out}
		}
		if incompleteErr != nil {
			continue
		}
		if len(chunk.Choices) > 0 {
			d := chunk.Choices[0].Delta
			if d.ReasoningContent != "" {
				timer.Reset(time.Duration(idleSeconds) * time.Second)
				if !emitted && onKeepAlive != nil && time.Since(lastKeepAlive) >= 8*time.Second {
					lastKeepAlive = time.Now()
					onKeepAlive()
				}
			}
			if d.Content != "" {
				emitted = true
				timer.Reset(time.Duration(idleSeconds) * time.Second)
				if err := delta(d.Content); err != nil {
					return usage, upstreamModel, err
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
		return usage, upstreamModel, ctx.Err()
	}
	if incompleteErr != nil {
		return usage, upstreamModel, incompleteErr
	}
	if scan.Err() != nil {
		return usage, upstreamModel, fmt.Errorf("%w: stream read: %v", ErrTemporary, scan.Err())
	}
	if finished && emitted {
		return usage, upstreamModel, nil
	}
	return usage, upstreamModel, fmt.Errorf("%w: %v", ErrTemporary, io.ErrUnexpectedEOF)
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
	lowerModel := strings.ToLower(e.Model)
	if (strings.Contains(lowerModel, "reasoner") || strings.Contains(lowerModel, "flash") || strings.Contains(lowerModel, "r1") || strings.Contains(lowerModel, "v4")) && seconds < 60 {
		seconds = 60
	}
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
