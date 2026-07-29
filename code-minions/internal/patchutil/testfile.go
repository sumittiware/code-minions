package patchutil

import (
	"path"
	"path/filepath"
	"strings"
)

// IsTestFile reports whether a repository-relative path is a test file.
//
// The pipeline is Go-only today (build and test steps invoke the Go toolchain), so
// the Go convention is authoritative here. The extra patterns cost nothing and mean
// the classification does not silently mislabel files if other ecosystems are added
// before this function is revisited.
func IsTestFile(p string) bool {
	clean := path.Clean(filepath.ToSlash(strings.TrimSpace(p)))
	if clean == "" || clean == "." {
		return false
	}

	base := path.Base(clean)

	// Go.
	if strings.HasSuffix(base, "_test.go") {
		return true
	}

	// Common conventions elsewhere.
	switch {
	case strings.HasSuffix(base, "_spec.rb"),
		strings.HasSuffix(base, ".test.ts"),
		strings.HasSuffix(base, ".test.tsx"),
		strings.HasSuffix(base, ".test.js"),
		strings.HasSuffix(base, ".spec.ts"),
		strings.HasSuffix(base, ".spec.js"),
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"),
		strings.HasSuffix(base, "_test.py"):
		return true
	}

	// A file inside a conventional test directory.
	for _, segment := range strings.Split(path.Dir(clean), "/") {
		switch segment {
		case "testdata", "__tests__":
			return true
		}
	}

	return false
}

// PartitionTestFiles splits paths into test files and the rest.
func PartitionTestFiles(paths []string) (testFiles, sourceFiles []string) {
	for _, p := range paths {
		if IsTestFile(p) {
			testFiles = append(testFiles, p)
			continue
		}
		sourceFiles = append(sourceFiles, p)
	}

	return testFiles, sourceFiles
}
