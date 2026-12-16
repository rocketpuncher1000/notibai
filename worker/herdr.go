package main

// "Open in herdr": a workspace for one task, with an agent waiting and nothing submitted.
// Commands and JSON shapes follow https://herdr.dev/tui/docs/cli-reference/.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type herdr struct {
	run    func(args ...string) ([]byte, error)
	launch func() error // opens herdr's own window, which also starts its server
	pause  time.Duration
}

type herdrError struct{ Code, Message string }

func (e *herdrError) Error() string { return "herdr: " + e.Message }

type herdrResult struct {
	Workspace struct {
		ID string `json:"workspace_id"`
	} `json:"workspace"`
	RootPane struct {
		ID string `json:"pane_id"`
	} `json:"root_pane"`
	Workspaces []struct {
		ID    string `json:"workspace_id"`
		Label string `json:"label"`
	} `json:"workspaces"`
}

func herdrPath() string {
	if p, err := exec.LookPath("herdr"); err == nil {
		return p
	}
	// The installer's default, for an app started before PATH changed.
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Herdr", "bin", "herdr.exe")
	if fileExists(p) {
		return p
	}
	return ""
}

func newHerdr(exe string) herdr {
	return herdr{
		pause: 500 * time.Millisecond,
		run: func(args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			var out, errOut bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errOut
			if err := cmd.Run(); err != nil {
				return nil, parseHerdrError(append(errOut.Bytes(), out.Bytes()...), err)
			}
			return out.Bytes(), nil
		},
		launch: func() error {
			cmd := exec.Command("cmd", "/c", "start", "", exe)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			return cmd.Run()
		},
	}
}

func parseHerdrError(out []byte, cause error) error {
	var e struct{ Error herdrError }
	if i := bytes.IndexByte(out, '{'); i >= 0 && json.NewDecoder(bytes.NewReader(out[i:])).Decode(&e) == nil && e.Error.Message != "" {
		return &e.Error
	}
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		msg = cause.Error()
	}
	code := ""
	if strings.Contains(msg, "no herdr server is running") {
		code = "server_not_running"
	}
	return &herdrError{code, msg}
}

func (h herdr) call(args ...string) (herdrResult, error) {
	var out struct{ Result herdrResult }
	raw, err := h.run(args...)
	if err != nil {
		return out.Result, err
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return out.Result, fmt.Errorf("herdr sent an unexpected reply to %s %s: %w", args[0], args[1], err)
		}
	}
	return out.Result, nil
}

// workspaces lists them, opening herdr first if it is not running.
func (h herdr) workspaces() (herdrResult, error) {
	res, err := h.call("workspace", "list")
	var he *herdrError
	if !errors.As(err, &he) || he.Code != "server_not_running" {
		return res, err
	}
	if err := h.launch(); err != nil {
		return res, fmt.Errorf("Could not start herdr: %w", err)
	}
	for i := 0; i < 20; i++ {
		time.Sleep(h.pause)
		if res, err = h.call("workspace", "list"); err == nil {
			break
		}
	}
	return res, err
}

type herdrTask struct {
	URL, Repo, Path, Branch string
	Trusted                 bool // the code to be opened is not from a fork
	Agent                   string
	Known                   string // workspace opened for this task before
}

var pullNumber = regexp.MustCompile(`/pull/(\d+)$`)

func (t herdrTask) label() string {
	n := t.URL[strings.LastIndex(t.URL, "/")+1:]
	return t.Repo + " #" + n
}

func (t herdrTask) agentName() string {
	h := fnv.New32a()
	h.Write([]byte(t.URL))
	return fmt.Sprintf("nb-%08x", h.Sum32())
}

// open returns the workspace id and a sentence about what happened.
func (h herdr) open(t herdrTask) (string, string, error) {
	list, err := h.workspaces()
	if err != nil {
		return "", "", err
	}
	for _, w := range list.Workspaces {
		if w.ID == t.Known && w.Label == t.label() {
			if _, err := h.call("workspace", "focus", w.ID); err != nil {
				return "", "", err
			}
			return w.ID, "Switched to " + w.Label + " in herdr.", nil
		}
	}

	var res herdrResult
	if m := pullNumber.FindStringSubmatch(t.URL); m != nil {
		branch, folder, err := prepareBranch(t, m[1])
		if err != nil {
			return "", "", err
		}
		if folder != "" { // already checked out there; never switch a folder's branch
			res, err = h.call("workspace", "create", "--cwd", folder, "--label", t.label(), "--focus")
		} else {
			res, err = h.call("worktree", "create", "--cwd", t.Path, "--branch", branch, "--label", t.label(), "--focus")
		}
		if err != nil {
			return "", "", err
		}
	} else if res, err = h.call("workspace", "create", "--cwd", t.Path, "--label", t.label(), "--focus"); err != nil {
		return "", "", err
	}

	ws, pane := res.Workspace.ID, res.RootPane.ID
	if ws == "" || pane == "" {
		return "", "", errors.New("herdr did not say which workspace it opened.")
	}
	done := "Opened " + t.label() + " in herdr."
	switch {
	case t.Agent == "":
		return ws, done, nil
	case !t.Trusted:
		return ws, done + " No agent started: this code may come from a fork. Review it first.", nil
	}
	if _, err := h.call("agent", "start", t.agentName(), "--kind", t.Agent, "--pane", pane); err != nil {
		return ws, done + " The agent did not start: " + err.Error(), nil
	}
	// Only the address, and send-text does not press Enter.
	if _, err := h.call("pane", "send-text", pane, "Look at "+t.URL+" "); err != nil {
		return ws, done + " The link could not be typed: " + err.Error(), nil
	}
	return ws, done + " The link is typed; press Enter there to send it.", nil
}

// prepareBranch makes sure a local branch holds the pull request. It returns
// the folder too when that branch is already checked out somewhere.
func prepareBranch(t herdrTask, number string) (branch, folder string, err error) {
	remotes, err := git(t.Path, "remote", "-v")
	if err != nil {
		return "", "", fmt.Errorf("Could not read the remotes of %s", t.Path)
	}
	remote := ""
	for _, line := range strings.Split(remotes, "\n") {
		if f := strings.Fields(line); len(f) > 1 && parseSlug(f[1]) == strings.ToLower(t.Repo) {
			remote = f[0]
			break
		}
	}
	if remote == "" {
		return "", "", fmt.Errorf("%s has no remote for %s", t.Path, t.Repo)
	}
	return checkoutTarget(t, remote, number)
}

func checkoutTarget(t herdrTask, remote, number string) (string, string, error) {
	// A fork's branch name is never matched against local branches.
	branch := "notibai/pr-" + number
	own := t.Trusted && t.Branch != "" && !strings.HasPrefix(t.Branch, "-")
	if own {
		branch = t.Branch
	}
	exists := func() bool {
		_, err := git(t.Path, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
		return err == nil
	}
	if folder := checkedOut(t.Path, branch); folder != "" {
		return branch, folder, nil
	}
	if !exists() {
		var err error
		if own {
			if err = fetch(t.Path, remote, branch); err == nil {
				_, err = git(t.Path, "branch", "--track", branch, remote+"/"+branch)
			}
		} else {
			err = fetch(t.Path, remote, "pull/"+number+"/head:"+branch)
		}
		if err != nil {
			return "", "", fmt.Errorf("Could not fetch the pull request. Check that git can reach %s from a terminal.", remote)
		}
	}
	return branch, "", nil
}

func fetch(dir, remote, ref string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "fetch", "--no-tags", remote, ref)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func checkedOut(dir, branch string) string {
	out, err := git(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	folder := ""
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			folder = p
		} else if line == "branch refs/heads/"+branch && fileExists(folder) {
			return filepath.FromSlash(folder)
		}
	}
	return ""
}
