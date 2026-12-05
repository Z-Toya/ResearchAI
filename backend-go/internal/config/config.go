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

type deepSeekConfig struct {
	BaseURL       string `yaml:"base_url"`
	APIKey        string `yaml:"api_key"`
	ChatModel     string `yaml:"chat_model"`
	ReasonerModel string `yaml:"reasoner_model"`
}

type apiNodesConfig struct {
	DeepSeek deepSeekConfig             `yaml:"deepseek"`
	Tiers    map[string]Pair            `yaml:"tiers"`
	Models   map[string]ConfiguredModel `yaml:"models"`
}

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
		Primary    int                        `yaml:"primary_timeout_seconds"`
		Backup     int                        `yaml:"backup_timeout_seconds"`
		Idle       int                        `yaml:"stream_idle_timeout_seconds"`
		Budget     int                        `yaml:"request_timeout_seconds"`
		Prices     string                     `yaml:"price_version"`
		CacheHours int                        `yaml:"cache_ttl_hours"`
		Tiers      map[string]Pair            `yaml:"-"`
		Models     map[string]ConfiguredModel `yaml:"-"`
	} `yaml:"llm_router"`
	DeepSeek deepSeekConfig `yaml:"-"`
	Origins  string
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
	nodesPath := strings.TrimSpace(os.Getenv("API_NODES_CONFIG"))
	var nodes apiNodesConfig
	if nodesPath != "" {
		nodes, err = loadAPINodes(nodesPath)
		if err != nil {
			return c, err
		}
	} else {
		nodes = loadLegacyEnvNodes()
	}
	c.DeepSeek, c.Router.Tiers, c.Router.Models = nodes.DeepSeek, nodes.Tiers, nodes.Models
	for id, entry := range c.Router.Models {
		if entry.Tier == "" {
			entry.Tier = "light"
		}
		if id == "" || id != strings.ToLower(strings.TrimSpace(id)) || !slices.Contains(modelTiers, entry.Tier) {
			return c, fmt.Errorf("invalid model id or tier for %q", id)
		}
		entry.Model = strings.TrimSpace(entry.Model)
		if entry.Model == "" {
			entry.Model = id
		}
		c.Router.Models[id] = entry
	}
	for key, target := range map[string]*string{"APP_PROFILE": &c.Profile, "BIND_ADDR": &c.Server.Bind, "FRONTEND_DIST": &c.Server.Static, "UPLOAD_DIR": &c.Server.Upload, "SQLITE_PATH": &c.Database.SQLite, "DB_DRIVER": &c.Database.Driver, "POSTGRES_DSN": &c.Database.DSN, "JWT_SECRET": &c.Auth.Secret, "RAG_BASE_URL": &c.RAG.URL, "RAG_SERVICE_TOKEN": &c.RAG.Token, "LLM_MODE": &c.Router.Mode, "CORS_ORIGINS": &c.Origins, "PRICE_VERSION": &c.Router.Prices} {
		if value, ok := os.LookupEnv(key); ok {
			*target = strings.TrimSpace(value)
		}
	}
	if c.Router.Tiers == nil {
		c.Router.Tiers = map[string]Pair{}
	}
	// Mock requests still use the same tier names as live requests.
	for _, tier := range modelTiers {
		if _, ok := c.Router.Tiers[tier]; !ok {
			c.Router.Tiers[tier] = Pair{}
		}
	}
	if c.DeepSeek != (deepSeekConfig{}) {
		chat := Endpoint{BaseURL: c.DeepSeek.BaseURL, Key: c.DeepSeek.APIKey, Model: c.DeepSeek.ChatModel}
		if validateEndpoint(chat) != nil || strings.TrimSpace(c.DeepSeek.ReasonerModel) == "" {
			return c, errors.New("deepseek live configuration requires HTTPS base_url, api_key, chat_model and reasoner_model")
		}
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

func loadLegacyEnvNodes() apiNodesConfig {
	var nodes apiNodesConfig
	dsBase := strings.TrimSpace(os.Getenv("DEEPSEEK_BASE_URL"))
	dsKey := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	dsChat := strings.TrimSpace(os.Getenv("DEEPSEEK_CHAT_MODEL"))
	dsReasoner := strings.TrimSpace(os.Getenv("DEEPSEEK_REASONER_MODEL"))
	if dsBase != "" || dsKey != "" || dsChat != "" || dsReasoner != "" {
		if dsChat == "" {
			dsChat = "deepseek-chat"
		}
		if dsReasoner == "" {
			dsReasoner = "deepseek-reasoner"
		}
		nodes.DeepSeek = deepSeekConfig{
			BaseURL:       dsBase,
			APIKey:        dsKey,
			ChatModel:     dsChat,
			ReasonerModel: dsReasoner,
		}
	}

	type legacySpec struct {
		tier         string
		envPrefix    string
		primaryModel string
		primaryIn    float64
		primaryOut   float64
		backupModel  string
		backupIn     float64
		backupOut    float64
	}
	specs := []legacySpec{
		{tier: "light", envPrefix: "LLM_LIGHT", primaryModel: "qwen-turbo", primaryIn: 0.3, primaryOut: 0.6, backupModel: "deepseek-chat", backupIn: 1.0, backupOut: 2.0},
		{tier: "long_context", envPrefix: "LLM_LONG", primaryModel: "qwen-long", primaryIn: 0.5, primaryOut: 2.0, backupModel: "deepseek-chat", backupIn: 1.0, backupOut: 2.0},
		{tier: "reasoning", envPrefix: "LLM_REASON", primaryModel: "deepseek-reasoner", primaryIn: 4.0, primaryOut: 16.0, backupModel: "qwen-max", backupIn: 4.0, backupOut: 12.0},
		{tier: "code", envPrefix: "LLM_CODE", primaryModel: "qwen-coder-plus", primaryIn: 1.5, primaryOut: 4.5, backupModel: "deepseek-chat", backupIn: 1.0, backupOut: 2.0},
	}
	readEndpoint := func(prefix, defaultModel string, inPrice, outPrice float64) Endpoint {
		baseURL := strings.TrimSpace(os.Getenv(prefix + "_URL"))
		apiKey := strings.TrimSpace(os.Getenv(prefix + "_KEY"))
		modelName := strings.TrimSpace(os.Getenv(prefix + "_MODEL"))
		if baseURL == "" && apiKey == "" && modelName == "" {
			return Endpoint{}
		}
		if modelName == "" {
			modelName = defaultModel
		}
		return Endpoint{
			Provider:    "openai_compat",
			Model:       modelName,
			BaseURL:     baseURL,
			Key:         apiKey,
			InputPrice:  inPrice,
			OutputPrice: outPrice,
		}
	}
	for _, spec := range specs {
		primary := readEndpoint(spec.envPrefix, spec.primaryModel, spec.primaryIn, spec.primaryOut)
		backup := readEndpoint(spec.envPrefix+"_BAK", spec.backupModel, spec.backupIn, spec.backupOut)
		if primary != (Endpoint{}) || backup != (Endpoint{}) {
			if nodes.Tiers == nil {
				nodes.Tiers = map[string]Pair{}
			}
			nodes.Tiers[spec.tier] = Pair{Primary: primary, Backup: backup}
		}
	}
	return nodes
}

func loadAPINodes(path string) (apiNodesConfig, error) {
	var nodes apiNodesConfig
	if path == "" {
		return nodes, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nodes, errors.New("cannot read API_NODES_CONFIG")
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&nodes); err != nil {
		return apiNodesConfig{}, errors.New("invalid API_NODES_CONFIG schema")
	}
	return nodes, nil
}

func validateEndpoint(e Endpoint) error {
	u, err := url.Parse(strings.TrimSpace(e.BaseURL))
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" ||
		!e.Configured() || strings.TrimSpace(e.Key) == "" || strings.TrimSpace(e.Model) == "" {
		return errors.New("model, HTTPS base URL and API key are required")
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
