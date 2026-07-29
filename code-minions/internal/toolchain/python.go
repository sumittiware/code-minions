package toolchain

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// NamePython is the stable identifier for the Python toolchain.
const NamePython = "python"

// DefaultPythonImage is used when config supplies no image for Python.
const DefaultPythonImage = "python:3.12"

// pythonFileRef matches a Python file reference in traceback or pytest output, e.g.
// `File "widget/calc.py", line 7` or `widget/calc_test.py:7: in test_x`.
var pythonFileRef = regexp.MustCompile(`([A-Za-z0-9_./\\-]+\.py)["']?[,:]\s*(?:line\s*)?\d+`)

// pythonInvalidRed are errors indicating the test file itself is not valid Python.
var pythonInvalidRed = []signal{
	{"SyntaxError", "the test file has a syntax error"},
	{"IndentationError", "the test file is indented incorrectly"},
	{"TabError", "the test file mixes tabs and spaces"},
	{"ERROR: file or directory not found", "the test path does not exist"},
	{"no tests ran", "the test file defines no runnable tests"},
	{"CollectError", "pytest could not collect the test file"},
}

// pythonValidRed are failures reflecting missing or incorrect behavior.
//
// Python differs from a compiled language here in a way worth being explicit about: a
// call to a function that does not exist is a run-time NameError, not a compile error,
// so it is shaped much like a genuinely broken test. ModuleNotFoundError is more
// ambiguous still — it can mean a not-yet-written module (valid red) or a missing
// dependency (an environment problem). Because the install step has already run by
// this point, reading it as valid red is the better default, and the green phase
// re-runs the tests so a false accept is caught downstream. The red-phase guarantee is
// therefore genuinely weaker in Python than in Go.
var pythonValidRed = []signal{
	{"AssertionError", "a test assertion failed"},
	{"NameError", "the test references a name that does not exist yet"},
	{"AttributeError", "the test uses an attribute or method that does not exist yet"},
	{"ModuleNotFoundError", "the test imports a module that does not exist yet"},
	{"ImportError", "the test imports a name that does not exist yet"},
	{"TypeError", "the test calls something with a signature that does not match yet"},
	{"NotImplementedError", "the implementation is a stub"},
	{"FAILED", "a test failed"},
	{"FAIL:", "a test failed"},
}

// pythonMarkers identify a Python repository, in the order they are checked.
var pythonMarkers = []string{
	"pyproject.toml",
	"requirements.txt",
	"setup.py",
	"setup.cfg",
	"Pipfile",
}

// pythonDefinition describes how to detect and drive a Python repository.
func pythonDefinition(image string) definition {
	if image == "" {
		image = DefaultPythonImage
	}

	return definition{
		name:    NamePython,
		markers: pythonMarkers,
		resolve: func(repo string) (*Toolchain, error) {
			return &Toolchain{
				Name:     NamePython,
				Language: "Python",
				Image:    image,

				Install:  pythonInstall(repo),
				PreCheck: []string{"python3", "-m", "compileall", "-q", "."},
				Test:     pythonTest(repo),

				// The container runs as the invoking user, so packages are installed
				// under HOME (which the sandbox points at the workspace). These make
				// the installed packages and entry points visible to later commands,
				// which run offline in a separate container.
				Env: []string{
					"PYTHONDONTWRITEBYTECODE=1",
					"PIP_DISABLE_PIP_VERSION_CHECK=1",
					"PYTHONPATH=.",
				},

				TestFileHint: "Python tests live in files named test_*.py (or *_test.py) " +
					"with functions named test_*; use plain assert statements, or " +
					"unittest.TestCase methods if the repository already does.",

				fileRef:    pythonFileRef,
				invalidRed: pythonInvalidRed,
				validRed:   pythonValidRed,
			}, nil
		},
	}
}

// pythonInstall picks the dependency install command for this repository.
//
// Invoked as `python3 -m pip` rather than a bare `pip`/`python`: PEP 394 does not
// guarantee either of those names exists, while `python3` is the one name every
// CPython 3 install is required to provide, and `-m pip` avoids depending on pip
// having its own console-script entry point on PATH.
//
// --user is required rather than stylistic: the sandbox runs commands as the invoking
// user, so writing to system site-packages fails. With HOME pointed at the workspace,
// --user installs into the workspace and therefore survives into the later offline
// test run, which is what makes install-then-test-offline work at all.
func pythonInstall(repo string) []string {
	if fileExists(filepath.Join(repo, "requirements.txt")) {
		return []string{"python3", "-m", "pip", "install", "--user", "-r", "requirements.txt"}
	}

	if fileExists(filepath.Join(repo, "pyproject.toml")) ||
		fileExists(filepath.Join(repo, "setup.py")) {
		return []string{"python3", "-m", "pip", "install", "--user", "-e", "."}
	}

	// A repository with only a marker like setup.cfg has nothing installable.
	return nil
}

// pythonTest picks the test runner for this repository.
//
// pytest is preferred when the repository declares it, since a pytest-style suite may
// not be discoverable by unittest. Otherwise stdlib unittest is used, so a repository
// with no test dependencies still runs without installing anything.
func pythonTest(repo string) []string {
	if declaresPytest(repo) {
		return []string{"python3", "-m", "pytest", "-q"}
	}

	return []string{"python3", "-m", "unittest", "discover", "-v"}
}

// declaresPytest reports whether the repository lists pytest as a dependency or
// configures it.
func declaresPytest(repo string) bool {
	for _, name := range []string{
		"requirements.txt", "requirements-dev.txt", "pyproject.toml",
		"setup.cfg", "tox.ini", "pytest.ini",
	} {
		if name == "pytest.ini" && fileExists(filepath.Join(repo, name)) {
			return true
		}

		data, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil {
			continue
		}

		if strings.Contains(strings.ToLower(string(data)), "pytest") {
			return true
		}
	}

	return false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
