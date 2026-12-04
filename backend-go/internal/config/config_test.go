package config

import (
	"strings"
	"testing"
)

func TestProductionChecks(t *testing.T) {
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("test-one", 6))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("test-two", 6))
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("APP_PROFILE", "production")
	for _, v := range []struct{ seed, quick, mode string }{{"true", "false", "live"}, {"false", "true", "live"}, {"false", "false", "mock"}, {"false", "false", "auto"}, {"false", "false", "live"}} {
		t.Setenv("SEED_DEMO", v.seed)
		t.Setenv("DEMO_QUICK_SWITCH", v.quick)
		t.Setenv("LLM_MODE", v.mode)
		t.Setenv("LLM_LIGHT_KEY", "")
		if _, e := Load(); e == nil {
			t.Fatal("unsafe production settings accepted")
		}
	}
}

func TestDeepSeekAutoConfig(t *testing.T) {
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("test-one", 6))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("test-two", 6))
	t.Setenv("APP_PROFILE", "demo")
	t.Setenv("LLM_MODE", "auto")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("QWEN_API_KEY", "")
	t.Setenv("QWEN_BASE_URL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Router.Mode != "mock" {
		t.Fatalf("expected mock when DEEPSEEK_API_KEY is empty, got %s", cfg.Router.Mode)
	}

	t.Setenv("DEEPSEEK_API_KEY", "sk-test-deepseek-key")
	cfgLive, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfgLive.Router.Mode != "live" {
		t.Fatalf("expected live when DEEPSEEK_API_KEY is set, got %s", cfgLive.Router.Mode)
	}
	if cfgLive.Router.Tiers["light"].Primary.Model != "deepseek-chat" || cfgLive.Router.Tiers["reasoning"].Primary.Model != "deepseek-reasoner" {
		t.Fatalf("unexpected DeepSeek tier models: %+v", cfgLive.Router.Tiers)
	}
	if cfgLive.Router.Tiers["reasoning"].Backup.Model != "deepseek-chat" {
		t.Fatalf("expected reasoning backup deepseek-chat, got %+v", cfgLive.Router.Tiers["reasoning"].Backup)
	}
}

func TestQwenCanEnableLiveWithoutDeepSeek(t *testing.T) {
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("test-one", 6))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("test-two", 6))
	t.Setenv("APP_PROFILE", "demo")
	t.Setenv("LLM_MODE", "auto")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("QWEN_BASE_URL", "http://localhost:1234/v1")
	t.Setenv("QWEN_API_KEY", "test-qwen")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Router.Mode != "live" || cfg.Router.Models["qwen-long"].Tier != "long_context" {
		t.Fatalf("expected live mode and the configured long-context entry")
	}
	for tier, name := range map[string]string{"light": "qwen-turbo", "long_context": "qwen-long", "reasoning": "qwen-max", "code": "qwen-coder-plus"} {
		if pair := cfg.Router.Tiers[tier]; pair.Primary.Model != name || pair.Primary.Key != "test-qwen" || !pair.Backup.Configured() {
			t.Fatalf("unexpected endpoints for tier %s", tier)
		}
	}
}
