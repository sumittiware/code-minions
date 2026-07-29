package toolchain

import "regexp"

// NameGo is the stable identifier for the Go toolchain.
const NameGo = "go"

// DefaultGoImage is used when config supplies no image for Go.
const DefaultGoImage = "golang:1.25"

// goFileRef matches a Go file reference in compiler or test output, e.g.
// "./internal/foo/bar.go:12:3: undefined: baz".
var goFileRef = regexp.MustCompile(`([A-Za-z0-9_./\\-]+\.go):\d+`)

// goInvalidRed are compiler messages indicating the test file is malformed rather than
// the behavior under test being absent.
var goInvalidRed = []signal{
	{"syntax error", "the test file has a syntax error"},
	{"expected declaration", "the test file is not valid Go"},
	{"expected statement", "the test file is not valid Go"},
	{"non-declaration statement outside function body", "the test file is not valid Go"},
	{"imported and not used", "the test file imports something it does not use"},
	{"declared and not used", "the test file declares an unused variable"},
	{"redeclared in this block", "the test file redeclares an existing identifier"},
	{"found packages", "the test file declares the wrong package"},
	{"expected 'package'", "the test file is missing a package clause"},
	{"no required module provides package", "the test file imports a module that is not available"},
}

// goValidRed are failures reflecting missing or incorrect behavior.
//
// In Go a test that references a not-yet-written function fails to compile, so
// "undefined:" is the ordinary red state for a new function rather than an error.
var goValidRed = []signal{
	{"--- FAIL:", "a test assertion failed"},
	{"undefined:", "the test references an identifier that does not exist yet"},
	{"has no field or method", "the test calls a method that does not exist yet"},
	{"not enough arguments", "the test calls an existing function with a different signature"},
	{"too many arguments", "the test calls an existing function with a different signature"},
	{"panic:", "the code under test panicked"},
}

// goDefinition describes how to detect and drive a Go repository.
func goDefinition(image string) definition {
	if image == "" {
		image = DefaultGoImage
	}

	return definition{
		name:    NameGo,
		markers: []string{"go.mod"},
		resolve: func(repo string) (*Toolchain, error) {
			return &Toolchain{
				Name:     NameGo,
				Language: "Go",
				Image:    image,

				// `go build` and `go test` resolve modules themselves, so there is
				// no separate install step and the whole run can stay offline.
				Install:  nil,
				PreCheck: []string{"go", "build", "./..."},
				Test:     []string{"go", "test", "./..."},

				TestFileHint: "Go tests live beside the code they test in files named " +
					"*_test.go, in the same package, with functions named TestXxx(t *testing.T).",

				fileRef:    goFileRef,
				invalidRed: goInvalidRed,
				validRed:   goValidRed,
			}, nil
		},
	}
}
