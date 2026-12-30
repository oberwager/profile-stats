package api

import (
	"testing"
	"time"

	"github.com/oberwager/profile-stats/internal/sources"
)

func TestFormatUptime(t *testing.T) {
	tests := []struct {
		seconds int64
		want    string
	}{
		{0, "0 hours"},
		{3600, "1 hours"},
		{3599, "0 hours"},
		{86400, "1 days 0 hours"},
		{86400 + 7200, "1 days 2 hours"},
		{3*86400 + 5*3600, "3 days 5 hours"},
	}
	for _, tc := range tests {
		got := formatUptime(tc.seconds)
		if got != tc.want {
			t.Errorf("formatUptime(%d) = %q, want %q", tc.seconds, got, tc.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		b    int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1023, "1023 B"},
		{1024, "1 KB"},
		{2048, "2 KB"},
		{1024 * 1024, "1.0 MB"},
		{int64(1.5 * 1024 * 1024), "1.5 MB"},
	}
	for _, tc := range tests {
		got := formatBytes(tc.b)
		if got != tc.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.b, got, tc.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		seconds int
		want    string
	}{
		{0, "0s"},
		{59, "59s"},
		{60, "1m 0s"},
		{90, "1m 30s"},
		{125, "2m 5s"},
	}
	for _, tc := range tests {
		got := formatDuration(tc.seconds)
		if got != tc.want {
			t.Errorf("formatDuration(%d) = %q, want %q", tc.seconds, got, tc.want)
		}
	}
}

func TestAllWorkflowRuns(t *testing.T) {
	now := time.Now()
	m := map[string][]sources.WorkflowRun{
		"repo1": {
			{Conclusion: "success", Status: "completed", CreatedAt: now},
		},
		"repo2": {
			{Conclusion: "failure", Status: "completed", CreatedAt: now},
			{Conclusion: "success", Status: "completed", CreatedAt: now},
		},
	}
	all := allWorkflowRuns(m)
	if len(all) != 3 {
		t.Errorf("len(allWorkflowRuns) = %d, want 3", len(all))
	}
}

func TestAllWorkflowRuns_Empty(t *testing.T) {
	all := allWorkflowRuns(map[string][]sources.WorkflowRun{})
	if len(all) != 0 {
		t.Errorf("len(allWorkflowRuns) = %d, want 0", len(all))
	}
}

func TestAllWorkflowRuns_Nil(t *testing.T) {
	all := allWorkflowRuns(nil)
	if all != nil {
		t.Errorf("expected nil for nil input, got %v", all)
	}
}
