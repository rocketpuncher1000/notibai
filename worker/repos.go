package main

import (
	"context"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Repo is a local clone or worktree.
type Repo struct {
	Path, Branch string
	Root         string   // the folder from Settings that this clone was found in
	Slugs        []string // lower-case owner/repo, one per GitHub remote
	Changed      []string // files with uncommitted or unpushed changes; filled during a sync, names only
	Todos        []Todo   // TODO notes in lines added on this branch; only where scanning is turned on
	Status       *CloneStatus
}

const maxDepth = 6

var skip = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, ".git": true, "AppData": true}

func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// scanRepos finds folders holding a .git directory or file (worktrees, submodules).
func scanRepos(roots []string) []Repo {
	var repos []Repo
	seen := map[string]bool{}
	for _, root := range roots {
		root = filepath.Clean(root)
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil // unreadable folders are skipped
			}
			if path != root && skip[d.Name()] {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(root, path)
			if rel != "." && strings.Count(rel, string(filepath.Separator)) >= maxDepth {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, ".git")); err != nil || seen[path] {
				return nil
			}
			seen[path] = true
			remotes, err := git(path, "remote", "-v")
			if err != nil {
				return nil
			}
			if slugs := parseRemotes(remotes); len(slugs) > 0 {
				repos = append(repos, Repo{Path: path, Root: root, Slugs: slugs})
			}
			return nil
		})
	}
	refreshBranches(repos)
	return repos
}

func refreshBranches(repos []Repo) {
	for i := range repos {
		b, err := git(repos[i].Path, "symbolic-ref", "--short", "-q", "HEAD")
		if err != nil {
			b = "" // detached or gone
		}
		repos[i].Branch = b
	}
}

// changedFiles lists the names of files changed here and not pushed yet: uncommitted
// changes, plus commits ahead of the upstream branch. Contents are never read.
func changedFiles(dir string) []string {
	var files []string
	seen := map[string]bool{}
	for _, args := range [][]string{
		{"-c", "core.quotepath=off", "diff", "--name-only", "HEAD"},
		{"-c", "core.quotepath=off", "diff", "--name-only", "@{upstream}...HEAD"}, // fails without an upstream, which is fine
	} {
		out, err := git(dir, args...)
		if err != nil {
			continue
		}
		for _, f := range strings.Split(out, "\n") {
			if f = strings.TrimSpace(f); f != "" && !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
	}
	return files
}

// refreshChanges reads local changes, but only in clones that a task with a file list points at.
func refreshChanges(repos []Repo, tasks []Task) {
	want := map[string]bool{}
	for _, t := range tasks {
		if len(t.Files) > 0 {
			want[strings.ToLower(t.Repo)], want[strings.ToLower(t.HeadRepo)] = true, true
		}
	}
	for i := range repos {
		repos[i].Changed = nil
		for _, s := range repos[i].Slugs {
			if want[s] {
				repos[i].Changed = changedFiles(repos[i].Path)
				break
			}
		}
	}
}

func parseRemotes(out string) []string {
	var slugs []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if s := parseSlug(f[1]); s != "" && !seen[s] {
			seen[s] = true
			slugs = append(slugs, s)
		}
	}
	return slugs
}

// parseSlug reads owner/repo from an HTTPS or SSH remote. SSH host aliases are
// accepted when their name contains "github", such as git@github-work:o/r.
func parseSlug(remote string) string {
	var host, path string
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		host, path = u.Hostname(), u.Path
	} else {
		h, p, ok := strings.Cut(remote, ":")
		if !ok {
			return ""
		}
		if i := strings.LastIndex(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		host, path = h, p
	}
	host = strings.ToLower(host)
	isGitHub := host == "github.com" || host == "ssh.github.com" || (!strings.Contains(host, ".") && strings.Contains(host, "github"))
	p := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if !isGitHub || len(p) != 2 || p[0] == "" || p[1] == "" {
		return ""
	}
	return strings.ToLower(p[0] + "/" + p[1])
}
