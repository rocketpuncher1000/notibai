package main

import "os/exec"

// Bump when the privacy policy or terms in ui/index.html change, so people are asked again.
const termsVersion = 3

type prereq struct {
	Name     string `json:"name"`
	Use      string `json:"use"`
	Required bool   `json:"required"`
	Found    *bool  `json:"found"` // nil when it cannot be checked from here
}

func prerequisites() []prereq {
	has := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	yes := func(b bool) *bool { return &b }
	return []prereq{
		{"GitHub account", "Your tasks come from here", true, nil},
		{"Git", "Finds your local clones and branches", true, yes(has("git"))},
		{"herdr", "For “Open in herdr”", true, yes(herdrAvailable())},
		{"Claude Code or Codex", "The agent herdr starts", false, yes(has("claude") || has("codex"))},
		{"GitHub CLI", "One-click sign-in", false, yes(has("gh"))},
	}
}
