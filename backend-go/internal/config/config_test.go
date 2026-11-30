package config

import (
	"strings"
	"testing"
)

func TestProductionChecks(t *testing.T) {
	t.Setenv("CONFIG_PATH", "../../config.yaml")
	t.Setenv("JWT_SECRET", strings.Repeat("test-one", 6))
	t.Setenv("RAG_SERVICE_TOKEN", strings.Repeat("test-two", 6))
	t.Setenv("APP_PROFILE", "production")
	for _, v := range []struct{ seed, quick, mode string }{{"true", "false", "live"}, {"false", "true", "live"}, {"false", "false", "mock"}, {"false", "false", "live"}} {
		t.Setenv("SEED_DEMO", v.seed)
		t.Setenv("DEMO_QUICK_SWITCH", v.quick)
		t.Setenv("LLM_MODE", v.mode)
		t.Setenv("LLM_LIGHT_KEY", "")
		if _, e := Load(); e == nil {
			t.Fatal("unsafe production settings accepted")
		}
	}
}
