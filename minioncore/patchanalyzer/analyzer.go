package patchanalyzer

import "strings"

type PatchStats struct {
	FilesModified []string
	LinesAdded    int
	LinesRemoved  int
}

func Analyze(patch string) PatchStats {

	lines := strings.Split(patch, "\n")

	stats := PatchStats{}

	fileSet := map[string]bool{}

	for _, l := range lines {

		if strings.HasPrefix(l, "+++ ") {
			file := strings.TrimPrefix(l, "+++ b/")
			fileSet[file] = true
		}

		if strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++") {
			stats.LinesAdded++
		}

		if strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---") {
			stats.LinesRemoved++
		}
	}

	for f := range fileSet {
		stats.FilesModified = append(stats.FilesModified, f)
	}

	return stats
}
