package audit

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Tier says when a file reaches the model.
//
// This is the distinction the whole tool exists for: a 40 KB AGENTS.md is paid
// for on every single request, while a 40 KB skill file costs nothing until the
// agent decides to open it. Tools that report "your repo has 120k tokens of
// agent config" collapse that difference and are useless for decisions.
type Tier string

const (
	// TierAlwaysOn is injected into the system prompt / first user message by
	// the runtime on every conversation, before the user types anything.
	TierAlwaysOn Tier = "always-on"
	// TierScoped is an instruction file that only applies inside a subtree
	// (e.g. services/api/AGENTS.md while editing services/api).
	TierScoped Tier = "scoped"
	// TierOnDemand is discoverable by the agent but loaded only when invoked.
	TierOnDemand Tier = "on-demand"
	// TierConfig is not context by itself, but it declares the surface the
	// agent may call into (MCP servers, hooks, permissions).
	TierConfig Tier = "config"
)

// File is one discovered agent-context file.
type File struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Tier   Tier   `json:"tier"`
	Bytes  int    `json:"bytes"`
	Lines  int    `json:"lines"`
	Tokens int    `json:"tokens"`

	content string
}

// Finding is a single actionable observation.
type Finding struct {
	Kind   string `json:"kind"`   // duplicate | oversize | near-duplicate | scope
	Tokens int    `json:"tokens"` // tokens involved, 0 when not applicable
	Detail string `json:"detail"`
	Fix    string `json:"fix"`
}

// Report is the complete audit result and the --json payload.
type Report struct {
	Tool         string  `json:"tool"`
	Version      string  `json:"version"`
	Root         string  `json:"root"`
	Estimator    string  `json:"estimator"`
	Window       int     `json:"window"`
	PricePerMTok float64 `json:"pricePerMTok"`

	Files []File `json:"files"`

	AlwaysOnTokens int     `json:"alwaysOnTokens"`
	ScopedTokens   int     `json:"scopedTokens"`
	OnDemandTokens int     `json:"onDemandTokens"`
	AlwaysOnShare  float64 `json:"alwaysOnSharePercent"`

	Grade             string  `json:"grade"`
	GradeBudget       int     `json:"gradeBudget"`
	CostPer1kSessions float64 `json:"costPer1kSessionsUSD"`

	MCPServers []string  `json:"mcpServers"`
	Findings   []Finding `json:"findings"`
}

// skipDirs are never worth walking: VCS metadata, dependency trees, build
// output. A vendored AGENTS.md is not the user's context and counting it would
// make every large repo look bloated.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true,
	"build": true, "target": true, ".venv": true, "venv": true, ".next": true,
	"coverage": true, ".idea": true, "__pycache__": true, ".mypy_cache": true,
	".terraform": true, ".gradle": true, "out": true, ".turbo": true,
	"testdata": true,
}

const maxFileBytes = 2 << 20 // 2 MiB guard against minified blobs

// soulFiles are the four prompt files a Nakama profile workspace keeps at its
// root. composeSoulSystemPrompt() concatenates every one that exists into the
// system prompt, so in that layout all of them are paid for on every request.
var soulFiles = map[string]bool{
	"SOUL.md":         true,
	"STYLE.md":        true,
	"INSTRUCTIONS.md": true,
	"MEMORY.md":       true,
}

// isSoulWorkspace reports whether dir looks like a Nakama profile workspace.
// SOUL.md is the marker: the name is distinctive enough that a stray match is
// unlikely, and a workspace that has not written STYLE or MEMORY yet should
// still be measured rather than silently ignored.
func isSoulWorkspace(dir string, dirs map[string]map[string]bool) bool {
	return dirs[dir]["SOUL.md"]
}

// classify maps a slash-separated relative path to (kind, tier).
// ok is false when the path is not agent context.
//
// dirs carries the filenames of each directory, because two conventions are
// only recognisable as a set: a Nakama workspace is a directory, not a filename.
func classify(rel string, dirs map[string]map[string]bool) (kind string, tier Tier, ok bool) {
	base := path.Base(rel)
	dir := path.Dir(rel)

	switch base {
	case "AGENTS.md", "CLAUDE.md", "GEMINI.md", "JULES.md", ".goosehints":
		if dir == "." || dir == ".claude" || dir == ".codex" {
			return "instructions", TierAlwaysOn, true
		}
		return "instructions", TierScoped, true
	case ".cursorrules", ".windsurfrules", ".clinerules", ".rules":
		if dir == "." {
			return "instructions", TierAlwaysOn, true
		}
	case "copilot-instructions.md":
		if dir == ".github" {
			return "instructions", TierAlwaysOn, true
		}
	case "AGENT.md", "README.agent.md":
		if dir == "." {
			return "instructions", TierAlwaysOn, true
		}
	case "SKILL.md":
		if strings.Contains("/"+rel, "/skills/") {
			return "skill", TierOnDemand, true
		}
	case "mcp.json", ".mcp.json":
		if base == ".mcp.json" || dir == ".cursor" || dir == ".vscode" || dir == ".claude" {
			return "mcp", TierConfig, true
		}
	case "settings.json":
		if dir == ".claude" {
			return "settings", TierConfig, true
		}
	case "config.toml":
		if dir == ".codex" {
			return "settings", TierConfig, true
		}
	}

	if strings.HasPrefix(rel, ".cursor/rules/") && strings.HasSuffix(base, ".mdc") {
		return "cursor-rule", TierOnDemand, true
	}
	if (strings.HasPrefix(rel, ".claude/commands/") ||
		strings.HasPrefix(rel, ".github/prompts/") ||
		strings.HasPrefix(rel, ".github/instructions/")) && strings.HasSuffix(base, ".md") {
		return "command", TierOnDemand, true
	}
	if strings.HasPrefix(rel, ".roo/rules/") || strings.HasPrefix(rel, ".continue/rules/") {
		if strings.HasSuffix(base, ".md") || strings.HasSuffix(base, ".mdc") {
			return "instructions", TierOnDemand, true
		}
	}

	// Nakama profile workspace: SOUL.md, STYLE.md, INSTRUCTIONS.md and MEMORY.md
	// sit together, and every one that exists is injected into the system prompt.
	// Without the directory check the always-on total for such a workspace reads
	// zero while the agent is paying for all four on every request.
	if soulFiles[base] && isSoulWorkspace(dir, dirs) {
		return "instructions", TierAlwaysOn, true
	}
	return "", "", false
}

// Discover walks root and returns every agent-context file it finds, plus the
// MCP server names declared by any MCP config.
func Discover(root, version string, window int, price float64) (*Report, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(abs); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, &os.PathError{Op: "open", Path: abs, Err: os.ErrInvalid}
	}

	files := make([]File, 0, 16)
	servers := []string{}
	serverSeen := map[string]bool{}

	// Load .agentdietignore if present
	ignoreMatcher, err := LoadIgnore(filepath.Join(abs, ".agentdietignore"))
	if err != nil {
		return nil, err
	}

	// The walk collects candidates before classifying any of them, because a
	// convention can be a directory rather than a filename, and WalkDir yields
	// siblings in alphabetical order: MEMORY.md arrives before SOUL.md.
	type candidate struct {
		rel       string
		info      fs.FileInfo
		isSymlink bool
		kind      string
		tier      Tier
	}
	var candidates []candidate
	dirNames := map[string]map[string]bool{}

	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable subtree: skip, do not abort the audit
		}
		if d.IsDir() {
			if p != abs && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(abs, p)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		// Skip ignored paths
		if ignoreMatcher.Match(rel) {
			return nil
		}

		isSymlink := d.Type()&fs.ModeSymlink != 0
		var (
			info    fs.FileInfo
			statErr error
		)
		if isSymlink {
			info, statErr = os.Stat(p)
			if statErr != nil || info.IsDir() {
				return nil
			}
		} else {
			info, statErr = d.Info()
			if statErr != nil {
				return nil
			}
		}
		candidates = append(candidates, candidate{rel: rel, info: info, isSymlink: isSymlink})

		dir := path.Dir(rel)
		if dirNames[dir] == nil {
			dirNames[dir] = map[string]bool{}
		}
		dirNames[dir][path.Base(rel)] = true
		return nil
	})
	if err != nil {
		return nil, err
	}

	classified := make([]candidate, 0, len(candidates))
	for _, c := range candidates {
		kind, tier, ok := classify(c.rel, dirNames)
		if !ok || kind == "" || c.info.Size() > maxFileBytes {
			continue
		}
		c.kind = kind
		c.tier = tier
		classified = append(classified, c)
	}

	sort.Slice(classified, func(i, j int) bool {
		a, b := classified[i], classified[j]
		if ra, rb := tierRank(a.tier), tierRank(b.tier); ra != rb {
			return ra < rb
		}
		if a.isSymlink != b.isSymlink {
			return !a.isSymlink
		}
		return a.rel < b.rel
	})

	var seenTargets []fs.FileInfo
	for _, c := range classified {
		dup := false
		for _, prev := range seenTargets {
			if os.SameFile(prev, c.info) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seenTargets = append(seenTargets, c.info)

		p := filepath.Join(abs, filepath.FromSlash(c.rel))
		data, readErr := os.ReadFile(p)
		if readErr != nil {
			continue
		}
		content := string(data)

		files = append(files, File{
			Path:    c.rel,
			Kind:    c.kind,
			Tier:    c.tier,
			Bytes:   len(data),
			Lines:   countLines(content),
			Tokens:  Estimate(content),
			content: content,
		})

		if c.tier == TierConfig && c.kind == "mcp" {
			for _, name := range mcpServerNames(content) {
				if !serverSeen[name] {
					serverSeen[name] = true
					servers = append(servers, name)
				}
			}
		}
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].Tier != files[j].Tier {
			return tierRank(files[i].Tier) < tierRank(files[j].Tier)
		}
		if files[i].Tokens != files[j].Tokens {
			return files[i].Tokens > files[j].Tokens
		}
		return files[i].Path < files[j].Path
	})
	sort.Strings(servers)

	r := &Report{
		Tool:         "agentdiet",
		Version:      version,
		Root:         abs,
		Estimator:    Estimator,
		Window:       window,
		PricePerMTok: price,
		Files:        files,
		MCPServers:   servers,
	}
	r.compute()
	return r, nil
}

func tierRank(t Tier) int {
	switch t {
	case TierAlwaysOn:
		return 0
	case TierScoped:
		return 1
	case TierOnDemand:
		return 2
	default:
		return 3
	}
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// mcpServerNames extracts declared server names from the three MCP config
// dialects in the wild: {mcpServers:...} (Claude/Cursor), {servers:...} (VS
// Code) and {mcp: {servers:...}}. Unknown shapes yield nothing rather than an
// error: this is a hint, not a validator.
func mcpServerNames(content string) []string {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return nil
	}
	keys := []string{"mcpServers", "servers"}
	var out []string
	for _, k := range keys {
		raw, ok := doc[k]
		if !ok {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		for name := range m {
			out = append(out, name)
		}
	}
	if raw, ok := doc["mcp"]; ok {
		var nested struct {
			Servers map[string]json.RawMessage `json:"servers"`
		}
		if err := json.Unmarshal(raw, &nested); err == nil {
			for name := range nested.Servers {
				out = append(out, name)
			}
		}
	}
	sort.Strings(out) // map iteration order is random; reports must not be
	return out
}
