package main

import "os/exec"

// Bump when the privacy policy or terms in ui/index.html change, so people are asked again.
const termsVersion = 4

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
		{"herdr, VS Code or Orca", "To open a task in your tool", false, yes(len(installedTools()) > 0)},
		{"Claude Code or Codex", "The agent herdr or Orca starts", false, yes(has("claude") || has("codex"))},
		{"GitHub CLI", "One-click sign-in", false, yes(has("gh"))},
	}
}
