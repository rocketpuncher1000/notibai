package main

import (
	"errors"
	"strings"
	"testing"
)

func fakeOrca(calls *[]string, exists bool) orca {
	return orca{
		copy: func(string) error { return nil },
		run: func(a ...string) error {
			*calls = append(*calls, strings.Join(a, " "))
			if len(a) > 1 && a[1] == "activate" && !exists {
				return &orcaError{Code: "selector_not_found", Message: "none"}
			}
			return nil
		},
	}
}

func TestOrcaCreatesThenReuses(t *testing.T) {
	task := herdrTask{URL: "https://github.com/Acme/API/issues/3", Repo: "Acme/API", Path: "C:/r", Trusted: true, Agent: "claude"}
	var calls []string
	if _, err := fakeOrca(&calls, false).open(task); err != nil {
		t.Fatal(err)
	}
	want := []string{"status", "worktree activate --worktree name:acme-api-issue-3", "repo add --path C:/r",
		"worktree create --repo path:C:/r --name acme-api-issue-3 --activate --issue 3 --agent claude"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls:\n%s", strings.Join(calls, "\n"))
	}
	calls = nil
	note, err := fakeOrca(&calls, true).open(task)
	if err != nil || len(calls) != 2 || !strings.HasPrefix(note, "Switched") {
		t.Fatal(note, calls, err)
	}
}

func TestOrcaRunsNothingFromForks(t *testing.T) {
	var calls []string
	_, err := fakeOrca(&calls, false).open(herdrTask{URL: "https://github.com/a/b/issues/1", Repo: "a/b", Path: "C:/r", Agent: "claude"})
	last := calls[len(calls)-1]
	if err != nil || strings.Contains(last, "--agent") || !strings.Contains(last, "--setup skip") {
		t.Fatal(last, err)
	}
}

func TestOrcaStopsOnOtherErrors(t *testing.T) {
	o := orca{copy: func(string) error { return nil }, run: func(a ...string) error {
		if a[0] == "worktree" {
			return &orcaError{Code: "runtime_unavailable", Message: "no"}
		}
		return nil
	}}
	if _, err := o.open(herdrTask{URL: "https://github.com/a/b/issues/1", Repo: "a/b"}); err == nil {
		t.Fatal("expected the error")
	}
}

func TestOrcaReplyAndCmdSafety(t *testing.T) {
	err := parseOrcaReply([]byte(`{"ok":false,"error":{"code":"repo_not_found","message":"x"}}`), errors.New("exit 1"))
	if err.(*orcaError).Code != "repo_not_found" || parseOrcaReply([]byte(`{"ok":true}`), nil) != nil {
		t.Fatal(err)
	}
	if safeForCmd([]string{`C:\a & calc`}) || !safeForCmd([]string{`C:\Program Files (x86)\a`}) {
		t.Fatal("cmd safety")
	}
}

func TestVSCodeOpensCloneAndCopiesLink(t *testing.T) {
	var opened, copied string
	v := vscode{start: func(f string) error { opened = f; return nil }, copy: func(s string) error { copied = s; return nil }}
	url := "https://github.com/a/b/issues/1"
	note, err := v.open(herdrTask{URL: url, Repo: "a/b", Path: "C:/r", Trusted: true})
	if err != nil || opened != "C:/r" || copied != url || !strings.Contains(note, "Ctrl+V") {
		t.Fatal(note, opened, copied, err)
	}
}

func TestPickTool(t *testing.T) {
	list := []tool{{"herdr", "herdr"}, {"orca", "Orca"}}
	if pickTool("orca", list) != "orca" || pickTool("vscode", list) != "herdr" || pickTool("", nil) != "" {
		t.Fatal("pickTool")
	}
}
