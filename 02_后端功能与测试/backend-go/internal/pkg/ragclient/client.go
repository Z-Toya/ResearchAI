package ragclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"researchai/internal/service"
	"sort"
	"strings"
	"time"
)

type Client struct {
	URL, Token string
	HTTP       *http.Client
}

type HTTPError struct {
	Status int
	Detail string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("rag HTTP %d: %s", e.Status, e.Detail) }

func New(base, token string, seconds int) *Client {
	return &Client{base, token, &http.Client{Timeout: time.Duration(seconds) * time.Second}}
}
func (c *Client) call(ctx context.Context, method, path, trace string, in, out any) error {
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Trace-ID", trace)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var detail struct {
			Detail string `json:"detail"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&detail)
		return &HTTPError{Status: res.StatusCode, Detail: strings.TrimSpace(detail.Detail)}
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
	}
	return nil
}
func (c *Client) Healthy(ctx context.Context) bool {
	return c.call(ctx, "GET", "/health", "", nil, nil) == nil
}
func (c *Client) Search(ctx context.Context, trace, project, query string, versions map[string]int) ([]service.Hit, error) {
	var res struct{ Hits []service.Hit }
	ids := make([]string, 0, len(versions))
	for id := range versions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	err := c.call(ctx, "POST", "/internal/search", trace, map[string]any{"project_id": project, "query": query, "top_k": 5, "paper_ids": ids, "paper_versions": versions}, &res)
	return res.Hits, err
}
func (c *Client) Parse(ctx context.Context, trace, project, paper, code string, version int) (service.Parsed, error) {
	var res service.Parsed
	err := c.call(ctx, "POST", "/internal/parse_pdf", trace, map[string]any{"project_id": project, "paper_id": paper, "paper_code": code, "file_path": project + "/" + paper + ".pdf", "index_version": version}, &res)
	return res, err
}
func (c *Client) Delete(ctx context.Context, trace, project, paper string) error {
	return c.call(ctx, "DELETE", "/internal/papers/"+url.PathEscape(project)+"/"+url.PathEscape(paper), trace, nil, nil)
}

func (c *Client) Prune(ctx context.Context, trace, project, paper string, keep int) error {
	return c.call(ctx, "DELETE", "/internal/papers/"+url.PathEscape(project)+"/"+url.PathEscape(paper)+fmt.Sprintf("?keep_version=%d", keep), trace, nil, nil)
}
