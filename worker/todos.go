package main

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Todo is a TODO or FIXME note on a line you added on the current branch.
type Todo struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

const (
	maxTodos    = 50      // per repository
	maxDiffSize = 8 << 20 // a larger diff is most likely generated code, so it is skipped
)

var (
	todoMark  = regexp.MustCompile(`\b(TODO|FIXME)\b`)
	hunkStart = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)`)
)

// folderKey makes folder paths comparable: Windows paths ignore case and trailing slashes.
func folderKey(folder string) string { return strings.ToLower(filepath.Clean(folder)) }

// parseTodos reads a zero-context unified diff and returns the added lines that hold a TODO or FIXME.
// Only added lines count, so notes that were already there are never shown.
func parseTodos(diff string) []Todo {
	var out []Todo
	file, line, inHunk := "", 0, false
	for _, l := range strings.Split(diff, "\n") {
		l = strings.TrimRight(l, "\r")
		switch {
		case strings.HasPrefix(l, "diff --git "):
			file, inHunk = "", false
		case !inHunk && strings.HasPrefix(l, "+++ "):
			file = strings.TrimSpace(strings.TrimPrefix(l, "+++ "))
			if file == "/dev/null" {
				file = ""
			}
			file = strings.TrimPrefix(file, "b/")
		case strings.HasPrefix(l, "@@"):
			inHunk = true
			if m := hunkStart.FindStringSubmatch(l); m != nil {
				line, _ = strconv.Atoi(m[1])
			}
		case inHunk && strings.HasPrefix(l, "+"):
			if file != "" && todoMark.MatchString(l) && len(out) < maxTodos {
				text := strings.TrimSpace(l[1:])
				if r := []rune(text); len(r) > 120 {
					text = string(r[:120]) + "…"
				}
				out = append(out, Todo{File: file, Line: line, Text: text})
			}
			line++
		case inHunk && strings.HasPrefix(l, " "):
			line++
		}
	}
	return out
}

// baseBranch finds the branch a feature branch is compared with, or "" when there is none.
func baseBranch(dir string) string {
	if out, err := git(dir, "symbolic-ref", "--short", "-q", "refs/remotes/origin/HEAD"); err == nil && out != "" {
		return out
	}
	for _, b := range []string{"origin/main", "origin/master", "main", "master"} {
		if _, err := git(dir, "rev-parse", "--verify", "-q", b); err == nil {
			return b
		}
	}
	return ""
}

// todosOnBranch lists notes in lines added since the branch left the default branch,
// including changes that are not committed yet. It reads only what git reports as added.
func todosOnBranch(dir string) []Todo {
	base := baseBranch(dir)
	if base == "" {
		return nil
	}
	fork, err := git(dir, "merge-base", "HEAD", base)
	if err != nil || fork == "" {
		return nil
	}
	diff, err := git(dir, "-c", "core.quotepath=off", "diff", "-U0", "--no-color", "--no-ext-diff", "--no-textconv", fork)
	if err != nil || len(diff) > maxDiffSize {
		return nil
	}
	return parseTodos(diff)
}

// refreshTodos scans clones in folders where TODO scanning is on, and only when a feature
// branch is checked out. Nothing is read anywhere else.
func refreshTodos(repos []Repo, on map[string]bool) {
	for i := range repos {
		repos[i].Todos = nil
		b := repos[i].Branch
		if !on[folderKey(repos[i].Root)] || b == "" || b == "HEAD" || b == "main" || b == "master" {
			continue
		}
		repos[i].Todos = todosOnBranch(repos[i].Path)
	}
}
