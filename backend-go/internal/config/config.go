package config

import (
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Endpoint struct {
	Provider, Model string
	BaseURL         string  `yaml:"base_url"`
	Key             string  `yaml:"api_key"`
	InputPrice      float64 `yaml:"input_price_per_1m"`
	OutputPrice     float64 `yaml:"output_price_per_1m"`
}
type Pair struct{ Primary, Backup Endpoint }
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
	} `yaml:"llm_router"`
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
			e.BaseURL = os.ExpandEnv(e.BaseURL)
			e.Key = os.ExpandEnv(e.Key)
		}
		c.Router.Tiers[tier] = pair
	}
	for key, target := range map[string]*string{"APP_PROFILE": &c.Profile, "BIND_ADDR": &c.Server.Bind, "FRONTEND_DIST": &c.Server.Static, "UPLOAD_DIR": &c.Server.Upload, "SQLITE_PATH": &c.Database.SQLite, "DB_DRIVER": &c.Database.Driver, "POSTGRES_DSN": &c.Database.DSN, "JWT_SECRET": &c.Auth.Secret, "RAG_BASE_URL": &c.RAG.URL, "RAG_SERVICE_TOKEN": &c.RAG.Token, "LLM_MODE": &c.Router.Mode, "CORS_ORIGINS": &c.Origins, "PRICE_VERSION": &c.Router.Prices} {
		if value, ok := os.LookupEnv(key); ok {
			*target = value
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
		for _, tier := range []string{"light", "long_context", "reasoning", "code"} {
			p := c.Router.Tiers[tier]
			for _, e := range []Endpoint{p.Primary, p.Backup} {
				u, err := url.Parse(e.BaseURL)
				if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || e.Model == "" || e.Key == "" {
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
