package audit

import (
	"bufio"
	"os"
	"path"
	"strings"
)

type IgnoreMatcher struct {
	patterns []string
}

func LoadIgnore(path string) (*IgnoreMatcher, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &IgnoreMatcher{}, nil
		}
		return nil, err
	}
	defer file.Close()

	var patterns []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return &IgnoreMatcher{patterns: patterns}, scanner.Err()
}

func (m *IgnoreMatcher) Match(rel string) bool {
	for _, p := range m.patterns {
		if p == rel {
			return true
		}
		if strings.HasSuffix(p, "/") && strings.HasPrefix(rel, strings.TrimSuffix(p, "/")) {
			return true
		}
		matched, _ := path.Match(p, rel)
		if matched {
			return true
		}
	}
	return false
}
