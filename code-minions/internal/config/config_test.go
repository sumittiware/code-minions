package config

import "testing"

func TestRepoAllowedEmptyListAllowsAll(t *testing.T) {
	g := Git{}

	if !g.RepoAllowed("https://github.com/anyone/anything") {
		t.Fatal("empty allowlist should permit any repository")
	}
}

func TestRepoAllowed(t *testing.T) {
	g := Git{AllowedRepos: []string{
		"github.com/acme",
		"github.com/other/specific-repo",
	}}

	allowed := []string{
		"https://github.com/acme/widget",
		"https://github.com/acme/widget.git",
		"git@github.com:acme/widget.git",
		"https://github.com/acme/nested/deep",
		"https://github.com/other/specific-repo",
		"HTTPS://GITHUB.COM/ACME/WIDGET",
	}

	for _, repo := range allowed {
		if !g.RepoAllowed(repo) {
			t.Errorf("expected %q to be allowed", repo)
		}
	}

	denied := []string{
		"https://github.com/evil/widget",
		"https://github.com/other/different-repo",
		// A shared name prefix must not be enough to match.
		"https://github.com/acme-evil/widget",
		"https://gitlab.com/acme/widget",
	}

	for _, repo := range denied {
		if g.RepoAllowed(repo) {
			t.Errorf("expected %q to be denied", repo)
		}
	}
}

func TestValidateRejectsUnknownDrivers(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name:   "sandbox driver",
			mutate: func(c *Config) { c.Sandbox.Driver = "vm" },
		},
		{
			name:   "storage driver",
			mutate: func(c *Config) { c.Storage.Driver = "postgres" },
		},
		{
			name:   "queue driver",
			mutate: func(c *Config) { c.Queue.Driver = "kafka" },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{}
			cfg.applyDefaults()
			tc.mutate(cfg)

			if err := cfg.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

// TestApplyDefaultsBoundsRepairLoop guards the setting that previously defaulted to
// zero, which made the repair loop exit before its first attempt.
func TestApplyDefaultsBoundsRepairLoop(t *testing.T) {
	cfg := &Config{}
	cfg.applyDefaults()

	if cfg.Agent.MaxRepairIterations <= 0 {
		t.Fatalf(
			"max_repair_iterations must default above zero, got %d",
			cfg.Agent.MaxRepairIterations,
		)
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("defaults should validate: %v", err)
	}
}
