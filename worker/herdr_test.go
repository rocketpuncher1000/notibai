package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fake(calls *[]string, running bool) herdr {
	return herdr{
		launch: func() error { running = true; *calls = append(*calls, "launch"); return nil },
		run: func(a ...string) ([]byte, error) {
			*calls = append(*calls, strings.Join(a, " "))
			switch {
			case !running:
				return nil, parseHerdrError([]byte("no herdr server is running at x; run `herdr`"), nil)
			case a[0] == "workspace" && a[1] == "list":
				return []byte(`{"result":{"workspaces":[{"workspace_id":"w1","label":"acme/api #7"}]}}`), nil
			case a[0] == "workspace" && a[1] == "create":
				return []byte(`{"result":{"workspace":{"workspace_id":"w2"},"root_pane":{"pane_id":"p1"}}}`), nil
			}
			return []byte(`{"result":{"type":"ok"}}`), nil
		},
	}
}

func TestOpenIssue(t *testing.T) {
	var calls []string
	task := herdrTask{URL: "https://github.com/acme/api/issues/3", Repo: "acme/api", Path: `C:\r`, Trusted: true, Agent: "claude"}
	ws, note, err := fake(&calls, false).open(task)
	if err != nil || ws != "w2" || !strings.Contains(note, "press Enter") {
		t.Fatal(ws, note, err)
	}
	want := []string{
		"workspace list", "launch", "workspace list",
		`workspace create --cwd C:\r --label acme/api #3 --focus`,
		"agent start " + task.agentName() + " --kind claude --pane p1",
		"pane send-text p1 Look at https://github.com/acme/api/issues/3 ",
	}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls:\n%s", strings.Join(calls, "\n"))
	}
}

func TestOpenReusesWorkspaceAndSkipsAgentForForks(t *testing.T) {
	var calls []string
	ws, _, err := fake(&calls, true).open(herdrTask{URL: "https://github.com/acme/api/pull/7", Repo: "acme/api", Known: "w1", Agent: "claude"})
	if err != nil || ws != "w1" || calls[len(calls)-1] != "workspace focus w1" {
		t.Fatal(ws, calls, err)
	}
	calls = nil
	_, note, err := fake(&calls, true).open(herdrTask{URL: "https://github.com/acme/api/issues/9", Repo: "acme/api", Agent: "claude"})
	if err != nil || !strings.Contains(note, "No agent started") || strings.Contains(strings.Join(calls, "|"), "agent start") {
		t.Fatal(note, calls, err)
	}
}

func TestHerdrError(t *testing.T) {
	err := parseHerdrError([]byte(`{"id":"1","error":{"code":"agent_pane_busy","message":"busy"}}`), nil)
	if err.(*herdrError).Code != "agent_pane_busy" {
		t.Error(err)
	}
}

func TestCheckoutTarget(t *testing.T) {
	root := t.TempDir()
	origin, clone := filepath.Join(root, "origin"), filepath.Join(root, "clone")
	sh := func(dir string, args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	sh(root, "init", "-q", "-b", "main", origin)
	sh(origin, "commit", "-q", "--allow-empty", "-m", "one")
	sh(origin, "update-ref", "refs/pull/5/head", "HEAD")
	sh(origin, "branch", "feat/x")
	sh(root, "clone", "-q", origin, clone)

	// A fork's "main" must not resolve to the local main.
	b, folder, err := checkoutTarget(herdrTask{Path: clone, Branch: "main"}, "origin", "5")
	if err != nil || b != "notibai/pr-5" || folder != "" {
		t.Fatal(b, folder, err)
	}
	b, folder, err = checkoutTarget(herdrTask{Path: clone, Branch: "feat/x", Trusted: true}, "origin", "6")
	if err != nil || b != "feat/x" || folder != "" {
		t.Fatal(b, folder, err)
	}
	b, folder, err = checkoutTarget(herdrTask{Path: clone, Branch: "main", Trusted: true}, "origin", "8")
	if err != nil || b != "main" || folder == "" {
		t.Fatal(b, folder, err)
	}
}
