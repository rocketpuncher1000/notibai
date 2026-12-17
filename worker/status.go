package main

// The one-line state of the clone behind a task, so it is clear whether work can start.

import (
	"strconv"
	"strings"
)

// CloneStatus is what `git status` says about a clone. Behind is as of the last fetch.
type CloneStatus struct {
	Branch      string `json:"branch"`   // empty when HEAD is detached
	Upstream    bool   `json:"upstream"` // false when there is nothing to compare with
	Ahead       int    `json:"ahead"`
	Behind      int    `json:"behind"`
	Uncommitted int    `json:"uncommitted"` // changed, staged, conflicted and untracked files
}

// cloneStatus returns nil when git cannot say. It takes no lock, so it never gets in
// the way of a git command the person is running.
func cloneStatus(dir string) *CloneStatus {
	out, err := git(dir, "--no-optional-locks", "status", "--porcelain=v2", "--branch")
	if err != nil {
		return nil
	}
	return parseStatus(out)
}

func parseStatus(out string) *CloneStatus {
	s := &CloneStatus{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 0:
		case f[0] != "#":
			s.Uncommitted++
		case len(f) == 3 && f[1] == "branch.head" && f[2] != "(detached)":
			s.Branch = f[2]
		case len(f) == 4 && f[1] == "branch.ab": // absent without a usable upstream
			s.Upstream = true
			s.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f[2], "+"))
			s.Behind, _ = strconv.Atoi(strings.TrimPrefix(f[3], "-"))
		}
	}
	return s
}

// refreshStatus reads the state of the clones that some task points at.
func refreshStatus(repos []Repo, tasks []Task) {
	want := map[string]bool{}
	for _, t := range tasks {
		want[strings.ToLower(t.Repo)], want[strings.ToLower(t.HeadRepo)] = true, true
	}
	for i := range repos {
		repos[i].Status = nil
		for _, s := range repos[i].Slugs {
			if want[s] {
				repos[i].Status = cloneStatus(repos[i].Path)
				break
			}
		}
	}
}
