package patchutil

import (
	"reflect"
	"testing"
)

func TestIsTestFile(t *testing.T) {
	testFiles := []string{
		"add_test.go",
		"internal/foo/bar_test.go",
		"./pkg/x_test.go",
		"spec/models/user_spec.rb",
		"src/app.test.ts",
		"src/app.spec.js",
		"tests/test_thing.py",
		"thing_test.py",
		"internal/foo/testdata/fixture.json",
		"src/__tests__/helper.js",
	}

	for _, f := range testFiles {
		if !IsTestFile(f) {
			t.Errorf("expected %q to be a test file", f)
		}
	}

	sourceFiles := []string{
		"add.go",
		"internal/foo/bar.go",
		"main.go",
		// A package named "test" is not a test file, and neither is a source file
		// that merely contains the word.
		"internal/testing/helper.go",
		"pkg/latest.go",
		"README.md",
		"contest.go",
	}

	for _, f := range sourceFiles {
		if IsTestFile(f) {
			t.Errorf("expected %q not to be a test file", f)
		}
	}
}

func TestPartitionTestFiles(t *testing.T) {
	gotTests, gotSource := PartitionTestFiles([]string{
		"add.go", "add_test.go", "internal/x.go", "internal/x_test.go",
	})

	wantTests := []string{"add_test.go", "internal/x_test.go"}
	wantSource := []string{"add.go", "internal/x.go"}

	if !reflect.DeepEqual(gotTests, wantTests) {
		t.Errorf("tests = %v, want %v", gotTests, wantTests)
	}

	if !reflect.DeepEqual(gotSource, wantSource) {
		t.Errorf("source = %v, want %v", gotSource, wantSource)
	}
}

func TestPartitionTestFilesEmpty(t *testing.T) {
	gotTests, gotSource := PartitionTestFiles(nil)

	if gotTests != nil || gotSource != nil {
		t.Fatalf("expected nil slices, got %v and %v", gotTests, gotSource)
	}
}
