package audit

import (
	"strings"
	"testing"
)

func TestNearDuplicateContainmentDirectionCrossTier(t *testing.T) {
	root := t.TempDir()

	base := strings.Join([]string{
		"Always run unit tests before committing any changes to the repository.",
		"Keep functions small, focused, and easy to reason about during code reviews.",
		"Document all public exported symbols with concise comments explaining intent.",
	}, "\n\n")

	extra := strings.Join([]string{
		"Validate every incoming JSON request payload strictly at the HTTP handler boundary.",
		"Return structured error responses with explicit HTTP status codes and correlation IDs.",
		"Use parameterized SQL queries exclusively and never concatenate user input into strings.",
		"Enforce request timeouts and context cancellation on all downstream database calls.",
		"Log handler latency and upstream failure metrics without exposing sensitive credentials.",
	}, "\n\n")

	writeFile(t, root, "AGENTS.md", base+"\n")
	writeFile(t, root, "services/api/AGENTS.md", base+"\n\n"+extra+"\n")

	rep, err := Discover(root, "test", 200000, 3.0)
	if err != nil {
		t.Fatal(err)
	}

	var agentsTokens int
	for _, f := range rep.Files {
		if f.Path == "AGENTS.md" {
			agentsTokens = f.Tokens
			break
		}
	}
	if agentsTokens == 0 {
		t.Fatal("AGENTS.md missing from report files")
	}

	var got *Finding
	for i := range rep.Findings {
		if rep.Findings[i].Kind == "near-duplicate" {
			got = &rep.Findings[i]
			break
		}
	}
	if got == nil {
		t.Fatalf("expected near-duplicate finding, got: %+v", rep.Findings)
	}
	wantPrefix := "AGENTS.md is 100% contained in services/api/AGENTS.md"
	if !strings.HasPrefix(got.Detail, wantPrefix) {
		t.Fatalf("Detail = %q, want prefix %q", got.Detail, wantPrefix)
	}
	if got.Tokens != agentsTokens {
		t.Fatalf("Tokens = %d, want %d (AGENTS.md tokens)", got.Tokens, agentsTokens)
	}
}

func TestNearDuplicateContainedFileTokensWhenSubsetHasMoreTokens(t *testing.T) {
	root := t.TempDir()

	pad := strings.Repeat(" --- ", 90)
	writeFile(t, root, "CLAUDE.md", strings.Join([]string{
		"Alpha rule one keeps builds reproducible." + pad,
		"Beta rule two keeps handlers stateless." + pad,
		"Gamma rule three keeps schemas versioned." + pad,
	}, "\n\n")+"\n")

	writeFile(t, root, "AGENTS.md", strings.Join([]string{
		"Alpha rule one keeps builds reproducible.",
		"Beta rule two keeps handlers stateless.",
		"Gamma rule three keeps schemas versioned.",
		"Delta rule four short.",
		"Echo rule five short.",
		"Foxtrot six rules now.",
		"Golf seven rules here.",
	}, "\n\n")+"\n")

	rep, err := Discover(root, "test", 200000, 3.0)
	if err != nil {
		t.Fatal(err)
	}

	var claudeTokens, agentsTokens int
	for _, f := range rep.Files {
		switch f.Path {
		case "CLAUDE.md":
			claudeTokens = f.Tokens
		case "AGENTS.md":
			agentsTokens = f.Tokens
		}
	}
	if claudeTokens <= agentsTokens {
		t.Fatalf("test setup invalid: CLAUDE.md tokens (%d) must exceed AGENTS.md tokens (%d)", claudeTokens, agentsTokens)
	}

	var got *Finding
	for i := range rep.Findings {
		if rep.Findings[i].Kind == "near-duplicate" {
			got = &rep.Findings[i]
			break
		}
	}
	if got == nil {
		t.Fatalf("expected near-duplicate finding, got: %+v", rep.Findings)
	}
	wantDetail := "CLAUDE.md is 100% contained in AGENTS.md"
	if got.Detail != wantDetail {
		t.Fatalf("Detail = %q, want %q", got.Detail, wantDetail)
	}
	if got.Tokens != claudeTokens {
		t.Fatalf("Tokens = %d, want %d (CLAUDE.md tokens, not minInt)", got.Tokens, claudeTokens)
	}
}

func TestNearDuplicateIgnoresPunctuationOnlyBlocks(t *testing.T) {
	root := t.TempDir()

	writeFile(t, root, "AGENTS.md", "# Rules\n\n---\n\nAlways run pytest before pushing backend changes to staging.\n")
	writeFile(t, root, "CLAUDE.md", "# Rules\n\n***\n\nNever mutate Terraform state manually in production accounts.\n")

	rep, err := Discover(root, "test", 200000, 3.0)
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range rep.Findings {
		if f.Kind == "near-duplicate" {
			t.Fatalf("unexpected near-duplicate finding from punctuation-only blocks: %+v", f)
		}
	}
}
