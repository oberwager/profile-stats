package sources

import (
	"strings"
	"testing"
)

func TestValidateRepoName(t *testing.T) {
	valid := []string{
		"profile-stats",
		"my.repo",
		"repo_name",
		"A1",
		strings.Repeat("a", 100),
	}
	for _, name := range valid {
		if err := validateRepoName(name); err != nil {
			t.Errorf("validateRepoName(%q) unexpected error: %v", name, err)
		}
	}

	invalid := []string{
		"",
		"has space",
		"has/slash",
		"has@at",
		strings.Repeat("a", 101),
	}
	for _, name := range invalid {
		if err := validateRepoName(name); err == nil {
			t.Errorf("validateRepoName(%q) expected error, got nil", name)
		}
	}
}

func TestValidateSlug(t *testing.T) {
	valid := []string{
		"default",
		"my-page",
		"abc123",
		strings.Repeat("a", 100),
	}
	for _, slug := range valid {
		if err := validateSlug(slug); err != nil {
			t.Errorf("validateSlug(%q) unexpected error: %v", slug, err)
		}
	}

	invalid := []string{
		"",
		"has_underscore",
		"has.dot",
		"has space",
		strings.Repeat("a", 101),
	}
	for _, slug := range invalid {
		if err := validateSlug(slug); err == nil {
			t.Errorf("validateSlug(%q) expected error, got nil", slug)
		}
	}
}

func TestSafeURL(t *testing.T) {
	tests := []struct {
		base     string
		segments []string
		wantErr  bool
		wantSub  string // substring the result must contain
	}{
		{
			base:     "https://api.github.com",
			segments: []string{"repos", "owner", "repo"},
			wantSub:  "https://api.github.com/repos/owner/repo",
		},
		{
			base:     "https://ghcr.io",
			segments: []string{"v2", "owner", "repo", "manifests/latest"},
			wantSub:  "ghcr.io/v2/owner/repo/manifests/latest",
		},
		{
			// url.JoinPath cleans traversal sequences — ../etc/passwd resolves to /etc/passwd,
			// so the repos prefix is stripped rather than traversed into a dangerous path.
			base:     "https://api.github.com",
			segments: []string{"repos", "../etc/passwd"},
			wantSub:  "api.github.com/etc/passwd",
		},
		{
			// special characters in a segment are percent-encoded
			base:     "https://api.github.com",
			segments: []string{"repos", "owner", "has space"},
			wantSub:  "has%20space",
		},
	}

	for _, tt := range tests {
		u, err := safeURL(tt.base, tt.segments...)
		if tt.wantErr && err == nil {
			t.Errorf("safeURL(%q, %v) expected error", tt.base, tt.segments)
			continue
		}
		if !tt.wantErr && err != nil {
			t.Errorf("safeURL(%q, %v) unexpected error: %v", tt.base, tt.segments, err)
			continue
		}
		if tt.wantSub != "" && !strings.Contains(u, tt.wantSub) {
			t.Errorf("safeURL result %q does not contain %q", u, tt.wantSub)
		}
	}
}
