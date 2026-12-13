package audit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

func TestIgnoreMatcherDirectoryBoundary(t *testing.T) {
	m := &IgnoreMatcher{
		patterns: []string{
			"docs/generated/",
			"AGENTS/",
		},
	}

	tests := []struct {
		path     string
		expected bool
	}{
		{"docs/generated/AGENTS.md", true},
		{"docs/generated/sub/CLAUDE.md", true},
		{"docs/generated/", true},
		{"AGENTS/AGENTS.md", true},
		{"docs/generated-v2/AGENTS.md", false},
		{"docs/generated_old/AGENTS.md", false},
		{"docs/generated.md", false},
		{"docs/generated", false},
		{"AGENTS.md", false},
	}

	for _, tt := range tests {
		if got := m.Match(tt.path); got != tt.expected {
			t.Errorf("Match(%q) = %v; want %v", tt.path, got, tt.expected)
		}
	}
}

func TestDiscoverIgnoreDirectoryBoundary(t *testing.T) {
	dir := t.TempDir()
	writeTestFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeTestFile(".agentdietignore", "AGENTS/\ndocs/generated/\n")
	writeTestFile("AGENTS.md", "Root agent instructions.\n")
	writeTestFile("AGENTS/AGENTS.md", "Ignored nested agent file.\n")
	writeTestFile("docs/generated/AGENTS.md", "Ignored generated agent file.\n")
	writeTestFile("docs/generated-v2/AGENTS.md", "Valid generated-v2 agent file.\n")

	rep, err := Discover(dir, "test", 200000, 3.0)
	if err != nil {
		t.Fatalf("Discover error: %v", err)
	}

	var got []string
	for _, f := range rep.Files {
		got = append(got, f.Path)
	}
	want := []string{"AGENTS.md", "docs/generated-v2/AGENTS.md"}
	if !slices.Equal(got, want) {
		t.Fatalf("Discover files = %v; want %v", got, want)
	}
}

func BenchmarkDiscoverIgnoredDir(b *testing.B) {
	dir := b.TempDir()
	writeBenchFile := func(rel, content string) {
		b.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}

	writeBenchFile(".agentdietignore", "docs/generated/\n")
	writeBenchFile("AGENTS.md", "Root agent instructions.\n")
	for i := range 500 {
		writeBenchFile(fmt.Sprintf("docs/generated/sub_%d/AGENTS.md", i), "Ignored generated instructions.\n")
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Discover(dir, "test", 200000, 3.0); err != nil {
			b.Fatal(err)
		}
	}
}
