package toolchain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name   string
		marker string
		want   string
	}{
		{"go.mod", "go.mod", NameGo},
		{"requirements.txt", "requirements.txt", NamePython},
		{"pyproject.toml", "pyproject.toml", NamePython},
		{"setup.py", "setup.py", NamePython},
		{"setup.cfg", "setup.cfg", NamePython},
		{"Pipfile", "Pipfile", NamePython},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, tc.marker, "")

			got, err := NewDefaultRegistry(nil).Detect(dir)
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}

			if got.Name != tc.want {
				t.Fatalf("Name = %q, want %q", got.Name, tc.want)
			}
		})
	}
}

// TestDetectPolyglotPrecedence pins first-match-wins detection order: a repository
// with markers for more than one language resolves deterministically to the earlier
// definition in the registry rather than by map iteration order.
func TestDetectPolyglotPrecedence(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module x\n\ngo 1.21\n")
	writeFile(t, dir, "requirements.txt", "flask\n")

	got, err := NewDefaultRegistry(nil).Detect(dir)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}

	if got.Name != NameGo {
		t.Fatalf("Name = %q, want %q (Go must win by registry order)", got.Name, NameGo)
	}
}

func TestDetectUnsupportedRepo(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", "")

	_, err := NewDefaultRegistry(nil).Detect(dir)
	if err == nil {
		t.Fatal("expected an error for a repository with no recognized marker")
	}

	if !strings.Contains(err.Error(), "go") || !strings.Contains(err.Error(), "python") {
		t.Errorf("error should name supported languages, got: %v", err)
	}
}

func TestDetectEmptyPath(t *testing.T) {
	if _, err := NewDefaultRegistry(nil).Detect(""); err == nil {
		t.Fatal("expected an error for an empty path")
	}
}

func TestResolveUnknownToolchain(t *testing.T) {
	if _, err := NewDefaultRegistry(nil).Resolve("ruby", t.TempDir()); err == nil {
		t.Fatal("expected an error for an unknown toolchain name")
	}
}

// TestImagesUsesConfiguredOverrides checks a caller-supplied image map takes effect,
// and that an unlisted language keeps its own default.
func TestImagesUsesConfiguredOverrides(t *testing.T) {
	reg := NewDefaultRegistry(map[string]string{NameGo: "golang:1.22"})

	images := reg.Images()

	if images[NameGo] != "golang:1.22" {
		t.Errorf("go image = %q, want overridden value", images[NameGo])
	}

	if images[NamePython] != DefaultPythonImage {
		t.Errorf("python image = %q, want default %q", images[NamePython], DefaultPythonImage)
	}
}

// TestPythonInstallResolvesPerRepo checks the install command depends on what the
// repository actually declares, not a fixed default.
func TestPythonInstallResolvesPerRepo(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(dir string)
		wantCmd string // substring expected in the resolved Install argv
	}{
		{
			name:    "requirements.txt",
			setup:   func(dir string) { writeFile(t, dir, "requirements.txt", "flask\n") },
			wantCmd: "requirements.txt",
		},
		{
			name:    "pyproject.toml only",
			setup:   func(dir string) { writeFile(t, dir, "pyproject.toml", "[project]\nname='x'\n") },
			wantCmd: "-e",
		},
		{
			name:    "setup.py only",
			setup:   func(dir string) { writeFile(t, dir, "setup.py", "") },
			wantCmd: "-e",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(dir)

			resolved, err := NewDefaultRegistry(nil).Resolve(NamePython, dir)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}

			if !containsArg(resolved.Install, tc.wantCmd) {
				t.Fatalf("Install = %v, expected an arg containing %q", resolved.Install, tc.wantCmd)
			}

			// --user is required: the sandbox runs as the invoking user, so a
			// system-wide install would fail: see pythonInstall's doc comment.
			if !containsArg(resolved.Install, "--user") {
				t.Errorf("Install = %v, expected --user", resolved.Install)
			}
		})
	}
}

// TestPythonTestRunnerResolvesPerRepo checks pytest is only selected when declared.
func TestPythonTestRunnerResolvesPerRepo(t *testing.T) {
	t.Run("declares pytest", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "requirements.txt", "pytest==8.0\n")

		tc, err := NewDefaultRegistry(nil).Resolve(NamePython, dir)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		if !containsArg(tc.Test, "pytest") {
			t.Fatalf("Test = %v, want pytest", tc.Test)
		}
	})

	t.Run("no test dependency declared", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "requirements.txt", "flask\n")

		tc, err := NewDefaultRegistry(nil).Resolve(NamePython, dir)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		if !containsArg(tc.Test, "unittest") {
			t.Fatalf("Test = %v, want unittest fallback", tc.Test)
		}
	})
}

func containsArg(argv []string, want string) bool {
	for _, a := range argv {
		if strings.Contains(a, want) {
			return true
		}
	}
	return false
}
