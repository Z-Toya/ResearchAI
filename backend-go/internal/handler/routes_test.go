package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"researchai/internal/config"
	"researchai/internal/model"
	"researchai/internal/router"
	"researchai/internal/service"
	"strings"
	"testing"
	"time"
)

type flaky struct {
	after bool
	count int
}

func (f *flaky) Stream(_ context.Context, _, _, _ string, write func(string) error) (*service.Usage, error) {
	f.count++
	if f.count == 1 {
		if f.after {
			_ = write("partial")
		}
		return nil, router.ErrTemporary
	}
	return nil, write("backup")
}
func TestM0(t *testing.T) {
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("b", 40))
	t.Setenv("APP_PROFILE", "demo")
	t.Setenv("DEMO_QUICK_SWITCH", "true")
	t.Setenv("LLM_MODE", "mock")
	t.Setenv("DB_DRIVER", "sqlite")
	cfg, e := config.Load()
	if e != nil {
		t.Fatal(e)
	}
	db, e := model.Open("sqlite", filepath.Join(t.TempDir(), "test.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	pool, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	if e = model.Migrate(db); e != nil {
		t.Fatal(e)
	}
	if e = model.Seed(db, "demo"); e != nil {
		t.Fatal(e)
	}
	cfg.Server.Upload = t.TempDir()
	api := New(db, cfg)
	srv := api.Routes()
	call := func(method, path, body, token, scope string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if scope != "" {
			req.Header.Set("X-Project-ID", scope)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}
	token := func(preset string) string {
		r := call("POST", "/auth/demo-switch", jsonText(map[string]string{"preset": preset}), "", "")
		var envelope struct{ Data struct{ Token string } }
		json.Unmarshal(r.Body.Bytes(), &envelope)
		if envelope.Data.Token == "" {
			t.Fatal(r.Body.String())
		}
		return envelope.Data.Token
	}
	s, m := token("student_lin"), token("mentor_zhu")
	t.Run("original PDF paths", func(t *testing.T) {
		projectDir := filepath.Join(cfg.Server.Upload, "proj-a")
		if err := os.Mkdir(projectDir, 0700); err != nil {
			t.Fatal(err)
		}
		const content = "%PDF-1.4\n"
		if err := os.WriteFile(filepath.Join(projectDir, "pA.pdf"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		for _, stored := range []string{"proj-a/pA.pdf", `proj-a\pA.pdf`} {
			if err := db.Exec("UPDATE papers SET file_path=? WHERE project_id='proj-a' AND id='pA'", stored).Error; err != nil {
				t.Fatal(err)
			}
			r := call("GET", "/projects/proj-a/papers/pA/file", "", s, "")
			if r.Code != 200 || r.Body.String() != content {
				t.Fatalf("%q: %d %s", stored, r.Code, r.Body)
			}
		}
		t.Run("linked upload root", func(t *testing.T) {
			alias := filepath.Join(t.TempDir(), "uploads")
			if err := os.Symlink(cfg.Server.Upload, alias); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			api.Cfg.Server.Upload = alias
			defer func() { api.Cfg.Server.Upload = cfg.Server.Upload }()
			r := call("GET", "/projects/proj-a/papers/pA/file", "", s, "")
			if r.Code != 200 || r.Body.String() != content {
				t.Fatalf("linked upload root: %d %s", r.Code, r.Body)
			}
		})
	})
	for _, c := range []struct {
		path, tok, scope string
		status           int
	}{{"/projects", s, "", 200}, {"/projects/proj-a/overview", s, "proj-a", 200}, {"/projects/proj-a/overview", s, "proj-b", 403}, {"/projects/proj-zhang/overview", s, "", 403}, {"/projects/proj-a/notes", m, "", 403}, {"/projects/proj-a/notes", s, "", 200}, {"/projects/proj-a/planning/config", s, "", 501}, {"/projects", "", "", 401}} {
		r := call("GET", c.path, "", c.tok, c.scope)
		if r.Code != c.status {
			t.Fatalf("%s %d %s", c.path, r.Code, r.Body)
		}
	}
	if r := call("POST", "/projects", `{"name":"M0 project"}`, s, ""); r.Code != 201 {
		t.Fatal(r.Body)
	}
	path := "/projects/proj-a/qa/stream"
	ask := func(key, q string) string {
		return jsonText(map[string]any{"client_request_id": key, "query": q, "scope": map[string]any{"paper_ids": []string{}}})
	}
	r := call("POST", path, ask("k1", "why"), s, "")
	for _, label := range []string{"event: trace", "event: delta", "event: citations", "event: done", `"status":"completed"`, `"step":4`} {
		if !strings.Contains(r.Body.String(), label) {
			t.Fatal(r.Body)
		}
	}
	again := call("POST", path, ask("k1", "why"), s, "")
	if again.Code != 200 || !strings.Contains(again.Body.String(), "event: done") {
		t.Fatal(again.Body)
	}
	if call("POST", path, ask("k1", "different"), s, "").Code != 409 {
		t.Fatal("expected conflict")
	}
	for _, after := range []bool{false, true} {
		f := &flaky{after: after}
		api.Model = f
		key := time.Now().String()
		rr := call("POST", path, ask(key, "why"), s, "")
		if after {
			if f.count != 1 || !strings.Contains(rr.Body.String(), `"status":"failed"`) {
				t.Fatal(rr.Body)
			}
		} else if f.count != 2 || !strings.Contains(rr.Body.String(), `"status":"fallback"`) {
			t.Fatal(rr.Body)
		}
	}
	var count int64
	db.Table("qa_messages").Where("client_request_id='k1' AND role='assistant'").Count(&count)
	if count != 1 {
		t.Fatal(count)
	}
}

// The SPA fallback must serve ES module assets with a JavaScript MIME type on every
// platform; pdf.js loads its worker through a dynamic import and browsers reject
// text/plain responses.
func TestStaticAssetsUseModuleMimeTypes(t *testing.T) {
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("a", 40))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("b", 40))
	t.Setenv("APP_PROFILE", "demo")
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("LLM_MODE", "mock")
	cfg, e := config.Load()
	if e != nil {
		t.Fatal(e)
	}
	db, e := model.Open("sqlite", filepath.Join(t.TempDir(), "test.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	pool, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	static := t.TempDir()
	cfg.Server.Static = static
	cfg.Server.Upload = t.TempDir()
	if e = os.MkdirAll(filepath.Join(static, "assets"), 0o755); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"pdf.worker.min-abc123.mjs", "index-abc123.js", "index-abc123.css", "index.html"} {
		if e = os.WriteFile(filepath.Join(static, "assets", name), []byte("/* fixture */"), 0o644); e != nil {
			t.Fatal(e)
		}
	}
	srv := New(db, cfg).Routes()
	expected := map[string]string{
		"/assets/pdf.worker.min-abc123.mjs": "text/javascript",
		"/assets/index-abc123.js":           "text/javascript",
		"/assets/index-abc123.css":          "text/css",
	}
	for path, want := range expected {
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		if rr.Code != 200 {
			t.Fatalf("%s status %d", path, rr.Code)
		}
		if got := rr.Header().Get("Content-Type"); !strings.HasPrefix(got, want) {
			t.Fatalf("%s Content-Type %q, want prefix %q", path, got, want)
		}
	}
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest("GET", "/assets/missing.mjs", nil))
	if rr.Code != 404 {
		t.Fatalf("missing asset status %d, want 404", rr.Code)
	}
}
