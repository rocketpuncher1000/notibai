package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sampleDiff = `diff --git a/auth/login.go b/auth/login.go
index 111..222 100644
--- a/auth/login.go
+++ b/auth/login.go
@@ -10,0 +11,3 @@ func Login() {
+	// TODO: rate limit this
+	x := 1
+	// FIXME handle expired codes
@@ -40 +43 @@ func other() {
-	old
+	// unrelated change
diff --git a/web/app.js b/web/app.js
new file mode 100644
--- /dev/null
+++ b/web/app.js
@@ -0,0 +1,2 @@
+const s = "++ not a header";
+// todo lower case is ignored, TODOS too, but TODO counts
diff --git a/old.txt b/old.txt
deleted file mode 100644
--- a/old.txt
+++ /dev/null
@@ -1 +0,0 @@
-TODO this was removed, so it is not shown
`

func TestParseTodos(t *testing.T) {
	got := parseTodos(sampleDiff)
	want := []Todo{
		{"auth/login.go", 11, "// TODO: rate limit this"},
		{"auth/login.go", 13, "// FIXME handle expired codes"},
		{"web/app.js", 2, "// todo lower case is ignored, TODOS too, but TODO counts"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d notes, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("note %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseTodosCapsAndTrims(t *testing.T) {
	var b strings.Builder
	b.WriteString("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -0,0 +1,80 @@\n")
	for i := 0; i < 80; i++ {
		b.WriteString("+// TODO " + strings.Repeat("x", 200) + "\n")
	}
	got := parseTodos(b.String())
	if len(got) != maxTodos {
		t.Errorf("got %d notes, want the cap of %d", len(got), maxTodos)
	}
	if n := len([]rune(got[0].Text)); n != 121 {
		t.Errorf("text length %d, want 120 characters and an ellipsis", n)
	}
}

func TestFolderKey(t *testing.T) {
	if folderKey(`C:\Code\`) != folderKey(`c:\code`) {
		t.Error("folder paths should compare without case or trailing slash")
	}
}

// run makes a throwaway repository and reads TODOs from a branch with real git.
func TestTodosOnBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	g := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g("init", "-q", "-b", "main")
	write("a.txt", "// TODO already on main, not ours\n")
	g("add", ".")
	g("commit", "-q", "-m", "base")
	g("checkout", "-q", "-b", "feat/x")
	write("b.txt", "line\n// FIXME committed on the branch\n")
	g("add", ".")
	g("commit", "-q", "-m", "work")
	write("a.txt", "// TODO already on main, not ours\n// TODO uncommitted edit\n")

	got := todosOnBranch(dir)
	if len(got) != 2 || got[0].File != "a.txt" || got[0].Line != 2 || got[1].File != "b.txt" || got[1].Line != 2 {
		t.Fatalf("unexpected notes: %+v", got)
	}

	repos := []Repo{{Path: dir, Root: filepath.Dir(dir), Branch: "feat/x"}, {Path: dir, Root: `D:\other`, Branch: "feat/x"}}
	refreshTodos(repos, map[string]bool{folderKey(filepath.Dir(dir)): true})
	if len(repos[0].Todos) != 2 || repos[1].Todos != nil {
		t.Errorf("only a folder with scanning on is read: %d and %v", len(repos[0].Todos), repos[1].Todos)
	}
	repos[0].Branch = "main"
	refreshTodos(repos, map[string]bool{folderKey(filepath.Dir(dir)): true})
	if repos[0].Todos != nil {
		t.Error("the default branch is never scanned")
	}
}

func TestBranchItemCarriesTodos(t *testing.T) {
	repos := []Repo{{Path: `C:\r\api`, Slugs: []string{"acme/api"}, Branch: "feat/x", Todos: []Todo{{"a.go", 3, "// TODO x"}}}}
	items := Rank([]Task{
		{URL: "pr", Repo: "acme/api", Source: "authored", Branch: "feat/x"},
		{URL: "other", Repo: "acme/api", Source: "mentioned"},
	}, repos)
	for _, it := range items {
		if it.ID == "pr" && (it.Kind != "branch" || len(it.Todos) != 1) {
			t.Errorf("branch item: kind %q todos %v", it.Kind, it.Todos)
		}
		if it.ID == "other" && len(it.Todos) != 0 {
			t.Errorf("only the branch row shows notes: %v", it.Todos)
		}
	}
}
