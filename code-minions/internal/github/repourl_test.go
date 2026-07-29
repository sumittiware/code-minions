package github

import "testing"

func TestParseRepoURL(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantOwner string
		wantName  string
		wantErr   bool
	}{
		{
			name: "https", raw: "https://github.com/acme/widget",
			wantOwner: "acme", wantName: "widget",
		},
		{
			name: "https with .git", raw: "https://github.com/acme/widget.git",
			wantOwner: "acme", wantName: "widget",
		},
		{
			name: "https with token", raw: "https://x-access-token:secret@github.com/acme/widget.git",
			wantOwner: "acme", wantName: "widget",
		},
		{
			name: "ssh scp style", raw: "git@github.com:acme/widget.git",
			wantOwner: "acme", wantName: "widget",
		},
		{
			name: "ssh url", raw: "ssh://git@github.com/acme/widget.git",
			wantOwner: "acme", wantName: "widget",
		},
		{
			name: "trailing slash", raw: "https://github.com/acme/widget/",
			wantOwner: "acme", wantName: "widget",
		},
		{name: "empty", raw: "", wantErr: true},
		{name: "no repo segment", raw: "https://github.com/acme", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, err := ParseRepoURL(tc.raw)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %v", repo)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if repo.Owner != tc.wantOwner || repo.Name != tc.wantName {
				t.Fatalf(
					"got %s/%s, want %s/%s",
					repo.Owner, repo.Name, tc.wantOwner, tc.wantName,
				)
			}
		})
	}
}
