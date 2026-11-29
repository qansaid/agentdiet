package audit

import (
	"testing"
)

func TestIgnoreMatcher(t *testing.T) {
	m := &IgnoreMatcher{
		patterns: []string{
			"docs/generated/AGENTS.md",
			"docs/generated/",
			"services/*/AGENTS.md",
		},
	}

	tests := []struct {
		path     string
		expected bool
	}{
		{"docs/generated/AGENTS.md", true},
		{"docs/generated/other.md", true},
		{"services/a/AGENTS.md", true},
		{"services/b/AGENTS.md", true},
		{"services/a/other.md", false},
		{"root.md", false},
	}

	for _, tt := range tests {
		if m.Match(tt.path) != tt.expected {
			t.Errorf("Match(%s) = %v; want %v", tt.path, m.Match(tt.path), tt.expected)
		}
	}
}
