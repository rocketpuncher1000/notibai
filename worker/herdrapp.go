package main

// "Open in herdr" for the herdr desktop app, driven by `herdr-app ls` and `herdr-app do`
// (see `herdr-app --skill`). Its terminals cannot be typed into without pressing Enter
// for every address, so the task link is put on the clipboard instead.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type herdrApp struct {
	run       func(args ...string) ([]byte, error)
	show      func() error // opens the window, or raises it
	copy      func(string) error
	worktrees string // where pull request worktrees are made
	pause     time.Duration
}

func herdrAppPath() string {
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "herdr-app", "herdr-app.exe")
	if fileExists(p) {
		return p
	}
	return ""
}

func newHerdrApp(exe string) herdrApp {
	return herdrApp{
		pause:     500 * time.Millisecond,
		worktrees: filepath.Join(os.Getenv("LOCALAPPDATA"), "NotiBai-worktrees"),
		run: func(args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			out, err := cmd.Output()
			var reply struct{ Error any }
			if json.Unmarshal(out, &reply) == nil && reply.Error != nil {
				return nil, fmt.Errorf("herdr: %v", reply.Error)
			}
			if err != nil {
				return nil, fmt.Errorf("herdr did not answer: %w", err)
			}
			return out, nil
		},
		show: func() error {
			cmd := exec.Command(exe)
			if err := cmd.Start(); err != nil {
				return err
			}
			return cmd.Process.Release()
		},
		copy: func(text string) error {
			cmd := exec.Command("clip")
			cmd.Stdin = strings.NewReader(text)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			return cmd.Run()
		},
	}
}

type space struct{ ID, Name string }

func (h herdrApp) spaces() ([]space, error) {
	raw, err := h.run("ls")
	if err != nil {
		// No window yet: open one and wait for it.
		if err := h.show(); err != nil {
			return nil, fmt.Errorf("Could not open herdr: %w", err)
		}
		for i := 0; i < 20 && err != nil; i++ {
			time.Sleep(h.pause)
			raw, err = h.run("ls")
		}
		if err != nil {
			return nil, err
		}
	}
	var out struct{ Spaces []space }
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("herdr sent an unexpected list of spaces.")
	}
	return out.Spaces, nil
}

func (h herdrApp) do(command string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	_, err = h.run("do", command, string(raw))
	return err
}

func (h herdrApp) open(t herdrTask) (string, error) {
	spaces, err := h.spaces()
	if err != nil {
		return "", err
	}
	var note string
	existing := ""
	for _, s := range spaces {
		if s.Name == t.label() {
			existing = s.ID
		}
	}
	if existing != "" {
		if err := h.do("space.select", map[string]any{"id": existing}); err != nil {
			return "", err
		}
		note = "Switched to " + t.label() + " in herdr."
	} else {
		folder, err := h.folder(t)
		if err != nil {
			return "", err
		}
		args := map[string]any{"name": t.label(), "folder": folder}
		note = "Opened " + t.label() + " in herdr."
		switch {
		case t.Agent == "":
		case !t.Trusted:
			note += " No agent started: this code may come from a fork. Review it first."
		default:
			args["argv"] = []string{t.Agent}
		}
		if err := h.do("space.new", args); err != nil {
			return "", err
		}
	}
	if err := h.copy(t.URL); err == nil {
		note += " Link copied: paste it with Ctrl+V."
	}
	if err := h.show(); err != nil {
		note += " Switch to the herdr window to see it."
	}
	return note, nil
}

// folder is the clone for an issue, or a place with the pull request checked out.
func (h herdrApp) folder(t herdrTask) (string, error) {
	m := pullNumber.FindStringSubmatch(t.URL)
	if m == nil {
		return t.Path, nil
	}
	branch, folder, err := prepareBranch(t, m[1])
	if err != nil || folder != "" {
		return folder, err
	}
	dir := filepath.Join(h.worktrees, strings.ReplaceAll(t.Repo, "/", "-")+"-pr-"+m[1])
	return dir, addWorktree(t.Path, dir, branch)
}

func addWorktree(repo, dir, branch string) error {
	if fileExists(dir) {
		return fmt.Errorf("%s already exists with a different branch. Remove it with git worktree remove.", dir)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "worktree", "add", dir, branch)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Could not create the worktree: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
