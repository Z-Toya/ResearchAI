package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setTestConfigEnv(t *testing.T, profile, mode string) {
	t.Helper()
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("API_NODES_CONFIG", "")
	t.Setenv("JWT_SECRET", strings.Repeat("test-one", 6))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("test-two", 6))
	t.Setenv("APP_PROFILE", profile)
	t.Setenv("LLM_MODE", mode)
	t.Setenv("SEED_DEMO", "false")
	t.Setenv("DEMO_QUICK_SWITCH", "false")
}

func setTestAPINodes(t *testing.T, contents string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "api-nodes.yaml")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("API_NODES_CONFIG", path)
}

func TestProductionChecks(t *testing.T) {
	setTestConfigEnv(t, "production", "live")
	for _, v := range []struct{ seed, quick, mode string }{{"true", "false", "live"}, {"false", "true", "live"}, {"false", "false", "mock"}, {"false", "false", "auto"}, {"false", "false", "live"}} {
		t.Setenv("SEED_DEMO", v.seed)
		t.Setenv("DEMO_QUICK_SWITCH", v.quick)
		t.Setenv("LLM_MODE", v.mode)
		if _, err := Load(); err == nil {
			t.Fatal("accepted unsafe production settings")
		}
	}
}

func TestDeepSeekNodesReadFromPrivateFile(t *testing.T) {
	setTestConfigEnv(t, "demo", "auto")
	t.Setenv("DEEPSEEK_API_KEY", "unused-env-key")
	t.Setenv("DEEPSEEK_BASE_URL", "https://legacy-node.invalid")
	cfg, err := Load()
	if err != nil || cfg.Router.Mode != "mock" {
		t.Fatalf("expected mock mode without the private file, mode=%q, err=%v", cfg.Router.Mode, err)
	}

	setTestAPINodes(t, `deepseek:
  base_url: https://test-node.invalid/v1
  api_key: fixture-key
  chat_model: fixture-chat
  reasoner_model: fixture-reasoner
`)
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Router.Mode != "live" {
		t.Fatalf("expected live mode with private nodes, got %s", cfg.Router.Mode)
	}
	light := cfg.Router.Tiers["light"].Primary
	reasoning := cfg.Router.Tiers["reasoning"]
	if light.BaseURL != "https://test-node.invalid/v1" || light.Key != "fixture-key" ||
		light.Model != "fixture-chat" || reasoning.Primary.Model != "fixture-reasoner" ||
		reasoning.Backup.Model != "fixture-chat" {
		t.Fatal("the router did not use the private file's endpoint and models")
	}
}

func TestGenericPrivateModelAndTier(t *testing.T) {
	setTestConfigEnv(t, "production", "live")
	setTestAPINodes(t, `models:
  example-long:
    provider: openai_compat
    tier: long_context
    model: fixture-long-model
    base_url: https://long-node.invalid/v1
    api_key: fixture-long-key
tiers:
  light:
    primary:
      provider: openai_compat
      model: fixture-light-model
      base_url: https://light-node.invalid/v1
      api_key: fixture-light-key
`)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Router.Mode != "live" || cfg.Router.Models["example-long"].Tier != "long_context" {
		t.Fatal("expected a live catalog model read from the private file")
	}
	if cfg.Router.Tiers["light"].Primary.Model != "fixture-light-model" ||
		cfg.Router.Tiers["long_context"].Primary.Model != "fixture-long-model" ||
		!cfg.hasConfiguredTiers() {
		t.Fatal("explicit and fallback router endpoints were not populated")
	}
}

func TestPrivateAPINodesRejectMissingAndInvalidFile(t *testing.T) {
	setTestConfigEnv(t, "demo", "auto")
	t.Setenv("API_NODES_CONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
	if _, err := Load(); err == nil || err.Error() != "cannot read API_NODES_CONFIG" {
		t.Fatalf("expected a missing-file error, got %v", err)
	}
	setTestAPINodes(t, "models: fixture-sensitive-value")
	if _, err := Load(); err == nil || err.Error() != "invalid API_NODES_CONFIG schema" {
		t.Fatalf("expected a schema error without file contents, got %v", err)
	}
}
