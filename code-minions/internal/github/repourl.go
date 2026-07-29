// Package github provides the minimal GitHub API surface code-minions needs:
// parsing clone URLs and opening pull requests.
package github

import (
	"fmt"
	"net/url"
	"strings"
)

// Repo identifies a GitHub repository.
type Repo struct {
	Owner string
	Name  string
}

func (r Repo) String() string { return r.Owner + "/" + r.Name }

// ParseRepoURL extracts owner and repository name from a git clone URL.
//
// It accepts HTTPS URLs (with or without embedded credentials) and scp-style SSH
// remotes, both with an optional .git suffix.
func ParseRepoURL(raw string) (Repo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Repo{}, fmt.Errorf("empty repository URL")
	}

	path := raw

	switch {
	case strings.HasPrefix(raw, "git@"), strings.HasPrefix(raw, "ssh://"):
		// git@github.com:owner/repo.git or ssh://git@github.com/owner/repo.git
		trimmed := strings.TrimPrefix(raw, "ssh://")
		if i := strings.Index(trimmed, ":"); i != -1 && !strings.Contains(trimmed[:i], "/") {
			path = trimmed[i+1:]
		} else if i := strings.Index(trimmed, "/"); i != -1 {
			path = trimmed[i+1:]
		}

	case strings.Contains(raw, "://"):
		u, err := url.Parse(raw)
		if err != nil {
			return Repo{}, fmt.Errorf("parse repository URL: %w", err)
		}
		path = u.Path
	}

	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")

	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return Repo{}, fmt.Errorf("cannot determine owner/repo from %q", raw)
	}

	// Take the final two segments so any host or nested prefix is ignored.
	owner := parts[len(parts)-2]
	name := parts[len(parts)-1]

	if owner == "" || name == "" {
		return Repo{}, fmt.Errorf("cannot determine owner/repo from %q", raw)
	}

	return Repo{Owner: owner, Name: name}, nil
}
