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

// Stream owns a first-token deadline and a separate deadline between body fragments.
func (ch Channel) Stream(ctx context.Context, tier, side, prompt string, delta func(string) error) (*service.Usage, error) {
	if ch.Config.Router.Mode == "mock" {
		msg := "【模拟回答】"
		if err := delta(msg); err != nil {
			return nil, err
		}
		line, _, _ := strings.Cut(prompt, "\n")
		if err := delta("课题内可核对的依据：" + line); err != nil {
			return nil, err
		}
		return nil, nil
	}
	pair := ch.Config.Router.Tiers[tier]
	e := pair.Primary
	seconds := ch.Config.Router.Primary
	if side == "backup" {
		e = pair.Backup
		seconds = ch.Config.Router.Backup
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(time.Duration(seconds)*time.Second, cancel)
	defer timer.Stop()
	body, _ := json.Marshal(map[string]any{"model": e.Model, "stream": true, "stream_options": map[string]bool{"include_usage": true}, "messages": []map[string]string{{"role": "system", "content": "仅使用本次授权资料作答。引用保留提供的锚点。没有资料时说明依据不足。"}, {"role": "user", "content": prompt}}})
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
			Choices []struct{ Delta struct{ Content string } }
			Usage   *struct {
				In  int `json:"prompt_tokens"`
				Out int `json:"completion_tokens"`
			}
			Error json.RawMessage
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil || len(chunk.Error) > 0 {
			return usage, ErrTemporary
		}
		if chunk.Usage != nil {
			usage = &service.Usage{In: chunk.Usage.In, Out: chunk.Usage.Out}
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			emitted = true
			timer.Reset(time.Duration(ch.Config.Router.Idle) * time.Second)
			if err := delta(chunk.Choices[0].Delta.Content); err != nil {
				return usage, err
			}
		}
	}
	return usage, fmt.Errorf("%w: %v", ErrTemporary, io.ErrUnexpectedEOF)
}
