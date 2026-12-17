package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseStatus(t *testing.T) {
	got := parseStatus("# branch.oid abc\n# branch.head feat/login\n# branch.upstream origin/feat/login\n# branch.ab +2 -5\n1 .M N... a\n2 R. N... b\nu UU N... c\n? new file.txt")
	if *got != (CloneStatus{Branch: "feat/login", Upstream: true, Ahead: 2, Behind: 5, Uncommitted: 4}) {
		t.Fatalf("%+v", got)
	}
	if got := parseStatus("# branch.head (detached)"); *got != (CloneStatus{}) {
		t.Fatalf("%+v", got)
	}
}

func TestCloneStatusOnARealClone(t *testing.T) {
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
	sh(root, "clone", "-q", origin, clone)
	sh(origin, "commit", "-q", "--allow-empty", "-m", "theirs")
	sh(clone, "fetch", "-q")
	sh(clone, "commit", "-q", "--allow-empty", "-m", "mine")
	if err := os.WriteFile(filepath.Join(clone, "new.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := cloneStatus(clone)
	if got == nil || *got != (CloneStatus{Branch: "main", Upstream: true, Ahead: 1, Behind: 1, Uncommitted: 1}) {
		t.Fatalf("%+v", got)
	}
	if cloneStatus(filepath.Join(root, "missing")) != nil {
		t.Fatal("expected nil")
	}
}
