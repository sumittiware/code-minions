package toolchain

import "testing"

// TestGoClassifyRed covers the distinction the red phase depends on for Go: a test
// that fails because the behavior is missing is a valid red state, while a test that
// fails because the test itself is broken is not.
func TestGoClassifyRed(t *testing.T) {
	tc := mustResolve(t, NameGo, "")

	tests := []struct {
		name   string
		passed bool
		output string
		want   RedVerdict
	}{
		{
			name:   "suite passes is not red",
			passed: true,
			output: "ok  \texample.com/widget\t0.2s",
			want:   RedNotRed,
		},
		{
			// The normal Go red state: a test calling a function that does not exist
			// yet is a compile error, and that is correct TDD.
			name:   "undefined identifier is valid red",
			output: "# example.com/widget [build failed]\n./add_test.go:6:5: undefined: Subtract",
			want:   RedValid,
		},
		{
			name:   "assertion failure is valid red",
			output: "--- FAIL: TestAdd (0.00s)\n    add_test.go:7: Add(2,3) = -1, want 5\nFAIL",
			want:   RedValid,
		},
		{
			name:   "missing method is valid red",
			output: "./x_test.go:9:7: c.Total undefined (type Cart has no field or method Total)",
			want:   RedValid,
		},
		{
			name:   "signature mismatch is valid red",
			output: "./x_test.go:9:7: not enough arguments in call to Add",
			want:   RedValid,
		},
		{
			name:   "panic is valid red",
			output: "panic: runtime error: index out of range [3]\nFAIL",
			want:   RedValid,
		},
		{
			name:   "syntax error is an invalid test",
			output: "./add_test.go:5:1: syntax error: unexpected }, expected expression",
			want:   RedInvalidTest,
		},
		{
			name:   "unused import is an invalid test",
			output: "./add_test.go:4:2: \"strings\" imported and not used",
			want:   RedInvalidTest,
		},
		{
			name:   "unused variable is an invalid test",
			output: "./add_test.go:8:3: declared and not used: got",
			want:   RedInvalidTest,
		},
		{
			name:   "wrong package is an invalid test",
			output: "found packages widget (add.go) and wrong (add_test.go)",
			want:   RedInvalidTest,
		},
		{
			name:   "redeclaration is an invalid test",
			output: "./add_test.go:10:6: TestAdd redeclared in this block",
			want:   RedInvalidTest,
		},
		{
			// An unrecognized failure is still a failing suite; the green phase
			// re-runs the tests and will catch anything this missed.
			name:   "unrecognized failure defaults to valid red",
			output: "FAIL\texample.com/widget\t0.1s",
			want:   RedValid,
		},
	}

	for _, tc2 := range tests {
		t.Run(tc2.name, func(t *testing.T) {
			got, reason := tc.ClassifyRed(tc2.passed, tc2.output)

			if got != tc2.want {
				t.Fatalf("verdict = %v, want %v (reason: %s)", got, tc2.want, reason)
			}

			if reason == "" {
				t.Error("expected a human-readable reason")
			}
		})
	}
}

// TestGoClassifyRedPrefersInvalidOverValid ensures a broken test file is not accepted
// as red just because the output also happens to contain a valid-red signal.
func TestGoClassifyRedPrefersInvalidOverValid(t *testing.T) {
	tc := mustResolve(t, NameGo, "")

	output := "./add_test.go:4:2: \"strings\" imported and not used\n" +
		"./add_test.go:6:5: undefined: Subtract"

	got, _ := tc.ClassifyRed(false, output)
	if got != RedInvalidTest {
		t.Fatalf("verdict = %v, want RedInvalidTest", got)
	}
}

// TestPythonClassifyRed covers the same distinction for Python, where a missing
// function is a runtime NameError rather than a compile error — the documented
// ambiguity this toolchain accepts.
func TestPythonClassifyRed(t *testing.T) {
	tc := mustResolve(t, NamePython, "")

	tests := []struct {
		name   string
		passed bool
		output string
		want   RedVerdict
	}{
		{
			name:   "suite passes is not red",
			passed: true,
			output: "3 passed in 0.01s",
			want:   RedNotRed,
		},
		{
			name:   "assertion error is valid red",
			output: "AssertionError: assert 2 == 4",
			want:   RedValid,
		},
		{
			name:   "name error for a not-yet-written function is valid red",
			output: "NameError: name 'subtract' is not defined",
			want:   RedValid,
		},
		{
			name:   "attribute error is valid red",
			output: "AttributeError: 'Cart' object has no attribute 'total'",
			want:   RedValid,
		},
		{
			name:   "module not found is valid red",
			output: "ModuleNotFoundError: No module named 'widget.subtract'",
			want:   RedValid,
		},
		{
			name:   "pytest FAILED summary is valid red",
			output: "FAILED test_widget.py::test_subtract - AssertionError",
			want:   RedValid,
		},
		{
			name:   "syntax error is an invalid test",
			output: "  File \"test_widget.py\", line 4\n    def test_x(:\n              ^\nSyntaxError: invalid syntax",
			want:   RedInvalidTest,
		},
		{
			name:   "indentation error is an invalid test",
			output: "IndentationError: unexpected indent",
			want:   RedInvalidTest,
		},
		{
			name:   "collection error is an invalid test",
			output: "ERRORS\n_____ ERROR collecting test_widget.py _____\nCollectError",
			want:   RedInvalidTest,
		},
	}

	for _, tc2 := range tests {
		t.Run(tc2.name, func(t *testing.T) {
			got, reason := tc.ClassifyRed(tc2.passed, tc2.output)

			if got != tc2.want {
				t.Fatalf("verdict = %v, want %v (reason: %s)", got, tc2.want, reason)
			}

			if reason == "" {
				t.Error("expected a human-readable reason")
			}
		})
	}
}

func mustResolve(t *testing.T, name, repo string) *Toolchain {
	t.Helper()

	tc, err := NewDefaultRegistry(nil).Resolve(name, repo)
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}

	return tc
}
