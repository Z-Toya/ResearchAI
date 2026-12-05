package handler

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
)

func (a *API) listAIModels(c *gin.Context) {
	response.OK(c, router.AvailableModels(a.Cfg))
}

// mockChatCompletions exposes a small OpenAI-compatible simulated AI model endpoint
// so local development and demos can invoke selectable models without external API keys.
func (a *API) mockChatCompletions(c *gin.Context) {
	if a.Cfg.Profile == "production" {
		missing(c)
		return
	}
	var req router.MockChatRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Messages) == 0 {
		bad(c)
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		req.Model = "deepseek-chat"
	}
	if !req.Stream {
		resp := router.SimulateChatCompletion(req)
		response.OK(c, resp)
		return
	}

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")

	resp := router.SimulateChatCompletion(req)
	content := ""
	if len(resp.Choices) > 0 {
		content = resp.Choices[0].Message.Content
	}
	runes := []rune(content)
	step := 48
	for i := 0; i < len(runes); i += step {
		end := i + step
		if end > len(runes) {
			end = len(runes)
		}
		chunk := map[string]any{
			"id":        resp.ID,
			"object":    "chat.completion.chunk",
			"created":   resp.Created,
			"model":     resp.Model,
			"simulated": true,
			"choices": []map[string]any{
				{
					"index": 0,
					"delta": map[string]string{"content": string(runes[i:end])},
				},
			},
		}
		b, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", b)
		c.Writer.Flush()
	}
	usageChunk, _ := json.Marshal(map[string]any{
		"id":      resp.ID,
		"object":  "chat.completion.chunk",
		"created": resp.Created,
		"model":   resp.Model,
		"choices": []any{},
		"usage":   resp.Usage,
	})
	_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", usageChunk)
	_, _ = fmt.Fprint(c.Writer, "data: [DONE]\n\n")
	c.Writer.Flush()
}
