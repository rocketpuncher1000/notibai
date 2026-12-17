package main

// "Open in" targets. Each gets a folder ready for the task and submits nothing to an agent.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type tool struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// installedTools lists what can be opened on this computer, in menu order.
func installedTools() []tool {
	list := []tool{}
	if herdrAvailable() {
		list = append(list, tool{"herdr", "herdr"})
	}
	if vscodePath() != "" {
		list = append(list, tool{"vscode", "VS Code"})
	}
	if orcaPath() != "" {
		list = append(list, tool{"orca", "Orca"})
	}
	return list
}

// pickTool keeps the saved choice while it is still installed.
func pickTool(saved string, list []tool) string {
	for _, t := range list {
		if t.ID == saved {
			return saved
		}
	}
	if len(list) > 0 {
		return list[0].ID
	}
	return ""
}

func worktreesDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "NotiBai-worktrees")
}

// ---- VS Code ----

func vscodePath() string {
	var guesses []string
	for _, base := range []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"), os.Getenv("ProgramFiles")} {
		guesses = append(guesses, filepath.Join(base, "Microsoft VS Code", "Code.exe"))
	}
	// code.cmd sits in bin next to Code.exe, wherever it was installed.
	if p, err := exec.LookPath("code"); err == nil {
		guesses = append(guesses, filepath.Join(filepath.Dir(filepath.Dir(p)), "Code.exe"))
	}
	for _, g := range guesses {
		if fileExists(g) {
			return g
		}
	}
	return ""
}

type vscode struct {
	start     func(folder string) error
	copy      func(string) error
	worktrees string
}

func newVSCode(exe string) vscode {
	return vscode{
		worktrees: worktreesDir(),
		copy:      copyText,
		// Code.exe is run directly, so no shell reads the folder name. It brings
		// an already open window of the same folder forward.
		start: func(folder string) error {
			cmd := exec.Command(exe, folder)
			if err := cmd.Start(); err != nil {
				return err
			}
			return cmd.Process.Release()
		},
	}
}

func (v vscode) open(t herdrTask) (string, error) {
	folder, err := herdrApp{worktrees: v.worktrees}.folder(t)
	if err != nil {
		return "", err
	}
	if err := v.start(folder); err != nil {
		return "", fmt.Errorf("Could not start VS Code: %w", err)
	}
	note := "Opened " + t.label() + " in VS Code."
	if !t.Trusted {
		note += " This code may come from a fork: review it before you trust the folder."
	}
	if v.copy(t.URL) == nil {
		note += " Link copied: paste it into your agent with Ctrl+V."
	}
	return note, nil
}

// ---- Orca ----

// orcaPath needs the command registered in Orca: Settings, General, Orca CLI.
func orcaPath() string {
	p, err := exec.LookPath("orca")
	if err != nil {
		return ""
	}
	return p
}

type orcaError struct{ Code, Message string }

func (e *orcaError) Error() string { return "Orca: " + e.Message }

type orca struct {
	run   func(args ...string) error
	copy  func(string) error
	pause time.Duration
}

// A .cmd launcher is read by cmd.exe, which gives these characters a meaning.
func safeForCmd(args []string) bool {
	for _, a := range args {
		if strings.ContainsAny(a, "&|<>^%!\"\r\n") {
			return false
		}
	}
	return true
}

func newOrca(exe string) orca {
	batch := strings.EqualFold(filepath.Ext(exe), ".cmd") || strings.EqualFold(filepath.Ext(exe), ".bat")
	return orca{
		pause: time.Second,
		copy:  copyText,
		run: func(args ...string) error {
			if batch && !safeForCmd(args) {
				return errors.New("A folder name has a character that cannot be passed to Orca safely.")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, append(args, "--json")...)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			out, err := cmd.Output()
			return parseOrcaReply(out, err)
		},
	}
}

// parseOrcaReply reads {"ok":false,"error":{...}} or falls back to the exit code.
func parseOrcaReply(out []byte, cause error) error {
	var reply struct {
		OK    *bool
		Error orcaError
	}
	if i := bytes.IndexByte(out, '{'); i >= 0 && json.NewDecoder(bytes.NewReader(out[i:])).Decode(&reply) == nil {
		if reply.OK != nil && !*reply.OK {
			return &reply.Error
		}
	}
	if cause != nil {
		return &orcaError{Message: cause.Error()}
	}
	return nil
}

var orcaName = regexp.MustCompile(`[^a-z0-9]+`)

var taskNumber = regexp.MustCompile(`/(pull|issues)/(\d+)$`)

func (o orca) ready() error {
	if o.run("status") == nil {
		return nil
	}
	if err := o.run("open"); err != nil {
		return fmt.Errorf("Could not start Orca: %w", err)
	}
	var err error
	for i := 0; i < 20; i++ {
		if err = o.run("status"); err == nil {
			break
		}
		time.Sleep(o.pause)
	}
	return err
}

func (o orca) open(t herdrTask) (string, error) {
	if err := o.ready(); err != nil {
		return "", err
	}
	note := "Opened " + t.label() + " in Orca."
	m := taskNumber.FindStringSubmatch(t.URL)
	name := ""
	if m != nil {
		kind := map[string]string{"pull": "pr", "issues": "issue"}[m[1]]
		name = strings.Trim(orcaName.ReplaceAllString(strings.ToLower(t.Repo), "-"), "-") + "-" + kind + "-" + m[2]
		// A worktree made for this task before is shown again.
		err := o.run("worktree", "activate", "--worktree", "name:"+name)
		var oe *orcaError
		switch {
		case err == nil:
			return o.finish(t, "Switched to "+t.label()+" in Orca."), nil
		case !errors.As(err, &oe) || oe.Code != "selector_not_found":
			return "", err
		}
	}

	// Fails harmlessly when the repository is already in Orca; a real problem
	// shows up in the next command.
	o.run("repo", "add", "--path", t.Path)
	if m == nil {
		if err := o.run("worktree", "activate", "--worktree", "path:"+t.Path); err != nil {
			return "", err
		}
		return o.finish(t, note), nil
	}

	args := []string{"worktree", "create", "--repo", "path:" + t.Path, "--name", name, "--activate"}
	if m[1] == "pull" {
		branch, _, err := prepareBranch(t, m[2])
		if err != nil {
			return "", err
		}
		args = append(args, "--base-branch", branch)
	} else {
		args = append(args, "--issue", m[2])
	}
	switch {
	case !t.Trusted:
		// Neither an agent nor the repository's setup script runs fork code.
		args = append(args, "--setup", "skip")
		note += " No agent or setup script started: this code may come from a fork. Review it first."
	case t.Agent != "":
		args = append(args, "--agent", t.Agent)
	}
	if err := o.run(args...); err != nil {
		return "", err
	}
	return o.finish(t, note), nil
}

func (o orca) finish(t herdrTask, note string) string {
	if o.copy(t.URL) == nil {
		note += " Link copied: paste it with Ctrl+V."
	}
	return note + " Switch to Orca to see it."
}
