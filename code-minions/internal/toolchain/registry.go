package toolchain

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// definition is the static half of a toolchain: how to recognize a repository, and how
// to resolve a Toolchain against it.
type definition struct {
	name    string
	markers []string
	resolve func(repo string) (*Toolchain, error)
}

// Registry resolves a repository to the toolchain that should drive it.
type Registry struct {
	// definitions are checked in order; see Detect.
	definitions []definition
}

// NewRegistry builds a registry from an explicit, ordered set of definitions.
func NewRegistry(defs ...definition) *Registry {
	return &Registry{definitions: defs}
}

// NewDefaultRegistry returns the supported toolchains.
//
// images maps a toolchain name to a container image; missing entries fall back to that
// language's default. Order here is detection precedence — see Detect.
func NewDefaultRegistry(images map[string]string) *Registry {
	return NewRegistry(
		goDefinition(images[NameGo]),
		pythonDefinition(images[NamePython]),
	)
}

// Names lists the supported toolchain names in detection order.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.definitions))
	for _, d := range r.definitions {
		names = append(names, d.name)
	}

	return names
}

// Images maps each toolchain name to the image it will use, for startup logging.
func (r *Registry) Images() map[string]string {
	out := make(map[string]string, len(r.definitions))

	for _, d := range r.definitions {
		tc, err := d.resolve("")
		if err != nil || tc == nil {
			continue
		}
		out[d.name] = tc.Image
	}

	return out
}

// Detect resolves the toolchain for a repository checked out at repoPath.
//
// Definitions are checked in registry order and the first whose marker file is present
// wins. A polyglot repository therefore resolves deterministically rather than by map
// iteration order, at the cost of ignoring the secondary language — an accepted limit
// while detection is repo-root only.
func (r *Registry) Detect(repoPath string) (*Toolchain, error) {
	if repoPath == "" {
		return nil, fmt.Errorf("toolchain: empty repository path")
	}

	for _, d := range r.definitions {
		for _, marker := range d.markers {
			if !fileExists(filepath.Join(repoPath, marker)) {
				continue
			}

			tc, err := d.resolve(repoPath)
			if err != nil {
				return nil, fmt.Errorf("toolchain %s: %w", d.name, err)
			}

			if tc == nil {
				return nil, fmt.Errorf("toolchain %s resolved to nothing", d.name)
			}

			return tc, nil
		}
	}

	return nil, fmt.Errorf(
		"could not determine the language of this repository: no marker file found "+
			"for any supported toolchain (%s). Expected one of: %s",
		strings.Join(r.Names(), ", "),
		strings.Join(r.allMarkers(), ", "),
	)
}

// Resolve returns the named toolchain resolved against a repository.
//
// Tools use this rather than Detect: the language is decided once by the
// detect_toolchain node and carried through workflow state, so later steps look it up
// by name instead of re-deriving it. The name comes from the registry, never from model
// output, so a tool can never be pointed at an arbitrary command.
func (r *Registry) Resolve(name, repoPath string) (*Toolchain, error) {
	for _, d := range r.definitions {
		if d.name != name {
			continue
		}

		tc, err := d.resolve(repoPath)
		if err != nil {
			return nil, fmt.Errorf("toolchain %s: %w", name, err)
		}

		return tc, nil
	}

	return nil, fmt.Errorf(
		"unknown toolchain %q (supported: %s)",
		name, strings.Join(r.Names(), ", "),
	)
}

// allMarkers lists every recognized marker file, for error messages.
func (r *Registry) allMarkers() []string {
	var out []string
	for _, d := range r.definitions {
		out = append(out, d.markers...)
	}

	sort.Strings(out)

	return out
}
