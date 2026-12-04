package config

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Endpoint struct {
	Provider, Model string
	BaseURL         string  `yaml:"base_url"`
	Key             string  `yaml:"api_key"`
	InputPrice      float64 `yaml:"input_price_per_1m"`
	OutputPrice     float64 `yaml:"output_price_per_1m"`
}
type Pair struct{ Primary, Backup Endpoint }

type ConfiguredModel struct {
	Endpoint `yaml:",inline"`
	Tier     string `yaml:"tier"`
	Label    string `yaml:"label"`
}

var modelTiers = []string{"light", "long_context", "reasoning", "code"}

func (e Endpoint) Configured() bool {
	return e.BaseURL != "" && e.Key != "" && e.Model != ""
}

func (c Config) ConfiguredTier(modelID string) string {
	for _, tier := range modelTiers {
		pair := c.Router.Tiers[tier]
		for _, endpoint := range []Endpoint{pair.Primary, pair.Backup} {
			if endpoint.Configured() && strings.EqualFold(endpoint.Model, modelID) {
				return tier
			}
		}
	}
	return ""
}

type Config struct {
	Profile string `yaml:"app_profile"`
	Seed    bool   `yaml:"seed_demo"`
	Server  struct {
		Port       int
		Bind, Mode string
		Static     string `yaml:"serve_frontend_dist"`
		Upload     string `yaml:"upload_dir"`
	}
	Database struct {
		Driver string
		SQLite string `yaml:"sqlite_path"`
		DSN    string `yaml:"postgres_dsn"`
	}
	Auth struct {
		Secret string `yaml:"jwt_secret"`
		Quick  bool   `yaml:"demo_quick_switch"`
	}
	RAG struct {
		URL     string `yaml:"base_url"`
		Token   string `yaml:"service_token"`
		Timeout int    `yaml:"timeout_seconds"`
	} `yaml:"rag_service"`
	Router struct {
		Mode       string
		Primary    int    `yaml:"primary_timeout_seconds"`
		Backup     int    `yaml:"backup_timeout_seconds"`
		Idle       int    `yaml:"stream_idle_timeout_seconds"`
		Budget     int    `yaml:"request_timeout_seconds"`
		Prices     string `yaml:"price_version"`
		CacheHours int    `yaml:"cache_ttl_hours"`
		Tiers      map[string]Pair
		Models     map[string]ConfiguredModel `yaml:"models"`
	} `yaml:"llm_router"`
	DeepSeek struct {
		BaseURL       string
		APIKey        string
		ChatModel     string
		ReasonerModel string
	}
	Origins string
}

func Load() (Config, error) {
	var c Config
	file := os.Getenv("CONFIG_PATH")
	if file == "" {
		file = "config.yaml"
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return c, err
	}
	if err = yaml.Unmarshal(raw, &c); err != nil {
		return c, err
	}
	for tier, pair := range c.Router.Tiers {
		for _, e := range []*Endpoint{&pair.Primary, &pair.Backup} {
			e.BaseURL = strings.TrimSpace(os.ExpandEnv(e.BaseURL))
			e.Key = strings.TrimSpace(os.ExpandEnv(e.Key))
		}
		c.Router.Tiers[tier] = pair
	}
	for id, entry := range c.Router.Models {
		if entry.Tier == "" {
			entry.Tier = "light"
		}
		if id == "" || id != strings.ToLower(strings.TrimSpace(id)) || !slices.Contains(modelTiers, entry.Tier) {
			return c, fmt.Errorf("invalid model id or tier for %q", id)
		}
		entry.BaseURL = strings.TrimSpace(os.ExpandEnv(entry.BaseURL))
		entry.Key = strings.TrimSpace(os.ExpandEnv(entry.Key))
		entry.Model = strings.TrimSpace(os.ExpandEnv(entry.Model))
		if entry.Model == "" {
			entry.Model = id
		}
		c.Router.Models[id] = entry
	}
	for key, target := range map[string]*string{"APP_PROFILE": &c.Profile, "BIND_ADDR": &c.Server.Bind, "FRONTEND_DIST": &c.Server.Static, "UPLOAD_DIR": &c.Server.Upload, "SQLITE_PATH": &c.Database.SQLite, "DB_DRIVER": &c.Database.Driver, "POSTGRES_DSN": &c.Database.DSN, "JWT_SECRET": &c.Auth.Secret, "RAG_BASE_URL": &c.RAG.URL, "RAG_SERVICE_TOKEN": &c.RAG.Token, "LLM_MODE": &c.Router.Mode, "CORS_ORIGINS": &c.Origins, "PRICE_VERSION": &c.Router.Prices, "DEEPSEEK_BASE_URL": &c.DeepSeek.BaseURL, "DEEPSEEK_API_KEY": &c.DeepSeek.APIKey, "DEEPSEEK_CHAT_MODEL": &c.DeepSeek.ChatModel, "DEEPSEEK_REASONER_MODEL": &c.DeepSeek.ReasonerModel} {
		if value, ok := os.LookupEnv(key); ok {
			*target = strings.TrimSpace(value)
		}
	}
	if c.DeepSeek.BaseURL == "" {
		c.DeepSeek.BaseURL = "https://api.deepseek.com/v1"
	}
	if c.DeepSeek.ChatModel == "" {
		c.DeepSeek.ChatModel = "deepseek-chat"
	}
	if c.DeepSeek.ReasonerModel == "" {
		c.DeepSeek.ReasonerModel = "deepseek-reasoner"
	}
	if c.Router.Tiers == nil {
		c.Router.Tiers = map[string]Pair{}
	}
	if c.DeepSeek.APIKey != "" {
		for _, tier := range modelTiers {
			pair := c.Router.Tiers[tier]
			primaryModel := c.DeepSeek.ChatModel
			primaryIn, primaryOut := 2.0, 8.0
			if tier == "reasoning" {
				primaryModel = c.DeepSeek.ReasonerModel
				primaryIn, primaryOut = 4.0, 16.0
			}
			if !pair.Primary.Configured() {
				pair.Primary = Endpoint{
					Provider:    "deepseek",
					Model:       primaryModel,
					BaseURL:     c.DeepSeek.BaseURL,
					Key:         c.DeepSeek.APIKey,
					InputPrice:  primaryIn,
					OutputPrice: primaryOut,
				}
			}
			if !pair.Backup.Configured() {
				pair.Backup = Endpoint{
					Provider:    "deepseek",
					Model:       c.DeepSeek.ChatModel,
					BaseURL:     c.DeepSeek.BaseURL,
					Key:         c.DeepSeek.APIKey,
					InputPrice:  2.0,
					OutputPrice: 8.0,
				}
			}
			c.Router.Tiers[tier] = pair
		}
	}
	configured := make(map[string]Endpoint)
	var firstConfigured Endpoint
	for _, id := range slices.Sorted(maps.Keys(c.Router.Models)) {
		entry := c.Router.Models[id]
		if !entry.Configured() {
			continue
		}
		if err := validateEndpoint(entry.Endpoint); err != nil {
			return c, fmt.Errorf("invalid live model settings for %s: %w", id, err)
		}
		if !firstConfigured.Configured() {
			firstConfigured = entry.Endpoint
		}
		if _, exists := configured[entry.Tier]; !exists {
			configured[entry.Tier] = entry.Endpoint
		}
	}
	if firstConfigured.Configured() {
		for _, tier := range modelTiers {
			pair := c.Router.Tiers[tier]
			if !pair.Primary.Configured() {
				pair.Primary = configured[tier]
				if !pair.Primary.Configured() {
					pair.Primary = firstConfigured
				}
			}
			if !pair.Backup.Configured() {
				pair.Backup = pair.Primary
			}
			c.Router.Tiers[tier] = pair
		}
	}
	for key, target := range map[string]*bool{"SEED_DEMO": &c.Seed, "DEMO_QUICK_SWITCH": &c.Auth.Quick} {
		if v, ok := os.LookupEnv(key); ok {
			*target, err = strconv.ParseBool(v)
			if err != nil {
				return c, fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	if v := os.Getenv("PORT"); v != "" {
		c.Server.Port, err = strconv.Atoi(v)
		if err != nil {
			return c, err
		}
	}
	if c.Server.Bind == "" {
		c.Server.Bind = "127.0.0.1"
	}
	if c.Profile != "demo" && c.Profile != "local" && c.Profile != "production" {
		return c, errors.New("unknown APP_PROFILE")
	}
	if c.Profile != "demo" && (c.Seed || c.Auth.Quick) {
		return c, errors.New("demo features require demo profile")
	}
	if c.Router.Mode == "auto" {
		if c.Profile == "production" {
			return c, errors.New("production requires explicit LLM_MODE=live")
		}
		if c.DeepSeek.APIKey != "" || firstConfigured.Configured() || c.hasConfiguredTiers() {
			c.Router.Mode = "live"
		} else {
			c.Router.Mode = "mock"
		}
	}
	if c.Router.Mode != "mock" && c.Router.Mode != "live" {
		return c, errors.New("unknown LLM_MODE")
	}
	for _, secret := range []string{c.Auth.Secret, c.RAG.Token} {
		if len(secret) < 32 || strings.Contains(strings.ToLower(secret), "changeme") {
			return c, errors.New("generate credentials with make init-local")
		}
	}
	if c.Auth.Secret == c.RAG.Token {
		return c, errors.New("use distinct credentials")
	}
	if c.Profile == "production" {
		c.Server.Mode = "release"
		if c.Router.Mode != "live" {
			return c, errors.New("production requires live model channels")
		}
	}
	if c.Router.Mode == "live" {
		for _, tier := range modelTiers {
			p := c.Router.Tiers[tier]
			for _, e := range []Endpoint{p.Primary, p.Backup} {
				if validateEndpoint(e) != nil {
					return c, fmt.Errorf("invalid live model settings for %s", tier)
				}
			}
		}
	}
	if c.Database.Driver == "postgres" && c.Database.DSN == "" {
		return c, errors.New("POSTGRES_DSN is required")
	}
	c.Database.SQLite, err = filepath.Abs(c.Database.SQLite)
	return c, err
}

func validateEndpoint(e Endpoint) error {
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || !e.Configured() {
		return errors.New("model, HTTP(S) base URL and API key are required")
	}
	return nil
}

func (c Config) hasConfiguredTiers() bool {
	for _, tier := range modelTiers {
		pair := c.Router.Tiers[tier]
		if !pair.Primary.Configured() || !pair.Backup.Configured() {
			return false
		}
	}
	return true
}
