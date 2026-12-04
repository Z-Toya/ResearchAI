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

type Channel struct {
	Config config.Config
	HTTP   *http.Client
}

func Classify(query string) string {
	q := strings.ToLower(query)
	for _, entry := range []struct {
		Tier  string
		Words []string
	}{{"code", []string{"代码", "脚本", "python", "debug"}}, {"reasoning", []string{"归因", "推理", "为什么", "实验设计", "原因"}}, {"long_context", []string{"对比", "比较", "综述", "全文", "多篇"}}} {
		for _, w := range entry.Words {
			if strings.Contains(q, w) {
				return entry.Tier
			}
		}
	}
	if len([]rune(q)) > 500 {
		return "long_context"
	}
	return "light"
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
		if err := delta("【模拟回答】"); err != nil {
			return nil, err
		}
		line, _, _ := strings.Cut(prompt, "\n")
		return nil, delta("课题内可核对的依据：" + line)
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
	body, _ := json.Marshal(map[string]any{
		"model":          e.Model,
		"stream":         true,
		"stream_options": map[string]bool{"include_usage": true},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": prompt},
		},
	})
	req, err := http.NewRequestWithContext(streamCtx, "POST", strings.TrimRight(e.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.Key)
	res, err := ch.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: transport", ErrTemporary)
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrTemporary, res.StatusCode)
	}
	if res.StatusCode/100 != 2 {
		rawErr, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		var apiErr struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(rawErr, &apiErr) == nil && strings.TrimSpace(apiErr.Error.Message) != "" {
			return nil, fmt.Errorf("model HTTP %d: %s", res.StatusCode, strings.TrimSpace(apiErr.Error.Message))
		}
		return nil, fmt.Errorf("model HTTP %d", res.StatusCode)
	}
	scan := bufio.NewScanner(res.Body)
	scan.Buffer(make([]byte, 4096), 2<<20)
	var usage *service.Usage
	emitted := false
	for scan.Scan() {
		line := scan.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			if !emitted {
				return usage, ErrTemporary
			}
			return usage, nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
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
		if json.Unmarshal([]byte(payload), &chunk) != nil || (len(chunk.Error) > 0 && string(chunk.Error) != "null") {
			return usage, ErrTemporary
		}
		if chunk.Usage != nil {
			usage = &service.Usage{In: chunk.Usage.In, Out: chunk.Usage.Out}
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
	}
	return usage, fmt.Errorf("%w: %v", ErrTemporary, io.ErrUnexpectedEOF)
}
