package toolchain

import "strings"

// RedVerdict is the outcome of inspecting a pre-implementation test run.
type RedVerdict int

const (
	// RedValid means the suite fails for a reason that reflects missing or
	// incorrect behavior — the state a test-first workflow is supposed to produce.
	RedValid RedVerdict = iota

	// RedNotRed means the suite passed, so the test proves nothing.
	RedNotRed

	// RedInvalidTest means the test code itself is broken, rather than the behavior
	// under test being absent.
	RedInvalidTest
)

func (v RedVerdict) String() string {
	switch v {
	case RedValid:
		return "valid_red"
	case RedNotRed:
		return "not_red"
	case RedInvalidTest:
		return "invalid_test"
	default:
		return "unknown"
	}
}

// signal maps a substring of tool output to a human-readable explanation.
type signal struct {
	needle string
	reason string
}

// match returns the first signal whose needle appears in output.
func match(signals []signal, output string) (signal, bool) {
	for _, s := range signals {
		if strings.Contains(output, s.needle) {
			return s, true
		}
	}

	return signal{}, false
}

// ClassifyRed decides whether a pre-implementation test run is a valid red state.
//
// Invalid-test signals are checked before valid-failure signals because a broken test
// file also produces a non-zero exit, and treating that as a legitimate red state
// would send the implementation phase off to satisfy a test that cannot even run for
// reasons unrelated to the behavior under test.
func (t *Toolchain) ClassifyRed(passed bool, output string) (RedVerdict, string) {
	if passed {
		return RedNotRed, "the test suite passed before any implementation was " +
			"written, so the test does not demonstrate the requested behavior"
	}

	if s, ok := match(t.invalidRed, output); ok {
		return RedInvalidTest, s.reason
	}

	if s, ok := match(t.validRed, output); ok {
		return RedValid, s.reason
	}

	// A non-zero exit with no recognized signal is still a failing suite. Treating
	// it as valid red is the safe default: the green phase re-runs the tests and
	// will catch anything this missed, whereas rejecting it would strand legitimate
	// failures that simply word themselves differently.
	return RedValid, "the test suite fails"
}
