package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds application configuration loaded from configs/config.yaml.
type Config struct {
	Server  Server  `yaml:"server"`
	Redis   Redis   `yaml:"redis"`
	Queue   Queue   `yaml:"queue"`
	Storage Storage `yaml:"storage"`
	Git     Git     `yaml:"git"`
	LLM     LLM     `yaml:"llm"`
	Agent   Agent   `yaml:"agent"`
	Sandbox Sandbox `yaml:"sandbox"`
}

// LLM holds configuration for the LLM client.
type LLM struct {
	APIKey  string `yaml:"api_key"`  // or OPENAI_API_KEY
	Model   string `yaml:"model"`    // e.g. gpt-4o-mini
	BaseURL string `yaml:"base_url"` // optional; OpenAI-compatible endpoint
}

// EffectiveAPIKey returns LLM.APIKey or the OPENAI_API_KEY environment variable.
func (l LLM) EffectiveAPIKey() string {
	if s := os.Getenv("OPENAI_API_KEY"); s != "" {
		return s
	}
	return l.APIKey
}

type Server struct {
	Port string `yaml:"port"`
}

type Redis struct {
	Host string `yaml:"host"`
	Port string `yaml:"port"`
}

// Addr returns "host:port" for the Redis connection.
func (r Redis) Addr() string {
	if r.Port == "" {
		r.Port = "6379"
	}
	if r.Host == "" {
		r.Host = "localhost"
	}
	return r.Host + ":" + r.Port
}

// Queue selects the task queue implementation.
type Queue struct {
	// Driver is "redis" or "memory". The memory queue is single-process and loses
	// queued work on restart; it exists for local development and tests.
	Driver string `yaml:"driver"`
}

// Storage selects the task store implementation.
type Storage struct {
	// Driver is "sqlite" or "memory".
	Driver string `yaml:"driver"`

	// Path is the SQLite database file.
	Path string `yaml:"path"`
}

// Git holds credentials and the repository allowlist.
type Git struct {
	Token string `yaml:"token"` // or GIT_TOKEN

	// AllowedRepos restricts which repositories a task may target, as
	// "host/owner" or "host/owner/repo" prefixes (e.g. "github.com/acme").
	//
	// An empty list allows any repository, which is only appropriate for local
	// development: an agent with a push credential should not be pointed at
	// arbitrary remotes.
	AllowedRepos []string `yaml:"allowed_repos"`
}

// EffectiveToken returns Git.Token or the GIT_TOKEN environment variable.
func (g Git) EffectiveToken() string {
	if s := os.Getenv("GIT_TOKEN"); s != "" {
		return s
	}
	return g.Token
}

// Agent holds pipeline behavior settings.
type Agent struct {
	// Workers is the number of concurrent task workers.
	Workers int `yaml:"workers"`

	// MaxRepairIterations bounds the green-phase code_repair loop. Past a small
	// number of attempts an LLM rarely converges, and each attempt costs a full
	// build-and-test cycle, so the default is deliberately low.
	MaxRepairIterations int `yaml:"max_repair_iterations"`

	// MaxTestIterations bounds the red-phase write_tests loop, which re-runs when
	// the authored test does not actually fail. A second attempt is worth trying
	// with feedback; beyond that the request usually has no meaningful test to
	// write first.
	MaxTestIterations int `yaml:"max_test_iterations"`

	// NodeRetries is the transient-failure retry count for nodes whose failure is
	// not a verification result.
	NodeRetries int `yaml:"node_retries"`

	// BranchPrefix prefixes the branch each task pushes.
	BranchPrefix string `yaml:"branch_prefix"`

	// DefaultBaseBranch is used when a task does not name a branch.
	DefaultBaseBranch string `yaml:"default_base_branch"`

	// MaxPatchFiles and MaxPatchLines bound a single applied patch.
	MaxPatchFiles int `yaml:"max_patch_files"`
	MaxPatchLines int `yaml:"max_patch_lines"`
}

// Sandbox controls how task commands are executed.
type Sandbox struct {
	// Driver is "docker" or "host".
	//
	// "docker" runs repository code and model-authored changes in a container with
	// no network and a read-only view of everything outside the workspace. "host"
	// runs them directly on this machine with the server's own privileges and is
	// only appropriate for local development against trusted repositories.
	Driver string `yaml:"driver"`

	// Image is the fallback container image for a toolchain with no entry in Images.
	Image string `yaml:"image"`

	// Images maps a toolchain name ("go", "python") to the container image its
	// commands run in. Languages need different toolchains available, so a single
	// image cannot serve them all; an unlisted language falls back to that
	// language's own default.
	Images map[string]string `yaml:"images"`

	// BaseDir is where per-task workspaces are created.
	BaseDir string `yaml:"base_dir"`

	Memory    string `yaml:"memory"`
	CPUs      string `yaml:"cpus"`
	PidsLimit int    `yaml:"pids_limit"`

	TestTimeout  time.Duration `yaml:"test_timeout"`
	BuildTimeout time.Duration `yaml:"build_timeout"`

	// InstallTimeout bounds dependency installation, which is slower than the other
	// steps because it reaches the network.
	InstallTimeout time.Duration `yaml:"install_timeout"`

	// RetainFailed keeps the workspace of a failed task for debugging.
	RetainFailed bool `yaml:"retain_failed"`
}

// Defaults for values a config file may omit.
const (
	DriverDocker = "docker"
	DriverHost   = "host"

	DriverSQLite = "sqlite"
	DriverMemory = "memory"

	DriverRedis = "redis"
)

// Load reads config from path and applies defaults.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	cfg.applyDefaults()

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Port == "" {
		c.Server.Port = "8080"
	}

	if c.Queue.Driver == "" {
		c.Queue.Driver = DriverRedis
	}

	if c.Storage.Driver == "" {
		c.Storage.Driver = DriverSQLite
	}
	if c.Storage.Path == "" {
		c.Storage.Path = "data/code-minions.db"
	}

	if c.LLM.Model == "" {
		c.LLM.Model = "gpt-4o-mini"
	}

	if c.Agent.Workers <= 0 {
		c.Agent.Workers = 4
	}
	if c.Agent.MaxRepairIterations <= 0 {
		c.Agent.MaxRepairIterations = 2
	}
	if c.Agent.MaxTestIterations <= 0 {
		c.Agent.MaxTestIterations = 2
	}
	if c.Agent.NodeRetries <= 0 {
		c.Agent.NodeRetries = 2
	}
	if c.Agent.BranchPrefix == "" {
		c.Agent.BranchPrefix = "minion"
	}
	if c.Agent.DefaultBaseBranch == "" {
		c.Agent.DefaultBaseBranch = "main"
	}
	if c.Agent.MaxPatchFiles <= 0 {
		c.Agent.MaxPatchFiles = 25
	}
	if c.Agent.MaxPatchLines <= 0 {
		c.Agent.MaxPatchLines = 2000
	}

	if c.Sandbox.Driver == "" {
		c.Sandbox.Driver = DriverDocker
	}
	if c.Sandbox.Image == "" {
		c.Sandbox.Image = "golang:1.25"
	}
	if c.Sandbox.BaseDir == "" {
		c.Sandbox.BaseDir = "/tmp/code-minions-workspaces"
	}
	if c.Sandbox.Memory == "" {
		c.Sandbox.Memory = "2g"
	}
	if c.Sandbox.CPUs == "" {
		c.Sandbox.CPUs = "2"
	}
	if c.Sandbox.PidsLimit <= 0 {
		c.Sandbox.PidsLimit = 512
	}
	if c.Sandbox.TestTimeout <= 0 {
		c.Sandbox.TestTimeout = 5 * time.Minute
	}
	if c.Sandbox.BuildTimeout <= 0 {
		c.Sandbox.BuildTimeout = 2 * time.Minute
	}
	if c.Sandbox.InstallTimeout <= 0 {
		c.Sandbox.InstallTimeout = 10 * time.Minute
	}
}

// Validate rejects configurations that cannot work.
func (c *Config) Validate() error {
	switch c.Sandbox.Driver {
	case DriverDocker, DriverHost:
	default:
		return fmt.Errorf(
			"sandbox.driver must be %q or %q, got %q",
			DriverDocker, DriverHost, c.Sandbox.Driver,
		)
	}

	switch c.Storage.Driver {
	case DriverSQLite, DriverMemory:
	default:
		return fmt.Errorf(
			"storage.driver must be %q or %q, got %q",
			DriverSQLite, DriverMemory, c.Storage.Driver,
		)
	}

	switch c.Queue.Driver {
	case DriverRedis, DriverMemory:
	default:
		return fmt.Errorf(
			"queue.driver must be %q or %q, got %q",
			DriverRedis, DriverMemory, c.Queue.Driver,
		)
	}

	return nil
}

// RepoAllowed reports whether a repository URL may be targeted.
//
// An empty allowlist permits everything; see Git.AllowedRepos.
func (g Git) RepoAllowed(repoURL string) bool {
	if len(g.AllowedRepos) == 0 {
		return true
	}

	normalized := normalizeRepoURL(repoURL)

	for _, allowed := range g.AllowedRepos {
		prefix := normalizeRepoURL(allowed)
		if prefix == "" {
			continue
		}

		if normalized == prefix || strings.HasPrefix(normalized, prefix+"/") {
			return true
		}
	}

	return false
}

// normalizeRepoURL reduces a repo URL or allowlist entry to "host/path" in lower
// case, without scheme, credentials, or .git suffix, so the two can be compared.
func normalizeRepoURL(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}

	if i := strings.Index(s, "://"); i != -1 {
		s = s[i+3:]
	}

	s = strings.TrimPrefix(s, "git@")

	// Strip any embedded credentials.
	if i := strings.LastIndex(s, "@"); i != -1 {
		s = s[i+1:]
	}

	// scp-style "host:owner/repo" becomes "host/owner/repo".
	if i := strings.Index(s, ":"); i != -1 && !strings.Contains(s[:i], "/") {
		s = s[:i] + "/" + s[i+1:]
	}

	s = strings.TrimSuffix(strings.Trim(s, "/"), ".git")

	return s
}
