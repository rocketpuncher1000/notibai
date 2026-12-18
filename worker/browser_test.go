package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A 32-bit build on 64-bit Windows is told that ProgramFiles is the "(x86)" folder. Chrome and Brave
// live in the real Program Files, which only ProgramW6432 points to.
func TestDetectBrowsersFrom32BitProcess(t *testing.T) {
	root := t.TempDir()
	real64, x86, local := filepath.Join(root, "Program Files"), filepath.Join(root, "Program Files (x86)"), filepath.Join(root, "Local")
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	state := `{"profile":{"info_cache":{"Profile 13":{"name":"Christine"}}}}`
	put(filepath.Join(real64, `Google\Chrome\Application\chrome.exe`), "x")
	put(filepath.Join(local, `Google\Chrome\User Data\Local State`), state)
	put(filepath.Join(x86, `Microsoft\Edge\Application\msedge.exe`), "x")
	put(filepath.Join(local, `Microsoft\Edge\User Data\Local State`), state)

	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("ProgramFiles", x86)
	t.Setenv("ProgramFiles(x86)", x86)
	t.Setenv("ProgramW6432", real64)

	got := map[string]bool{}
	for _, b := range detectBrowsers() {
		got[b.ID] = true
	}
	for _, id := range []string{"default", "Chrome/Profile 13", "Edge/Profile 13"} {
		if !got[id] {
			t.Errorf("%s was not detected: %v", id, got)
		}
	}

	// Without ProgramW6432 (a normal 64-bit process) the same machine still works.
	t.Setenv("ProgramW6432", "")
	t.Setenv("ProgramFiles", real64)
	if got := detectBrowsers(); len(got) != 3 {
		t.Errorf("a 64-bit process should find both browsers: %+v", got)
	}
}

func TestProgramDirsHasNoDuplicates(t *testing.T) {
	t.Setenv("ProgramW6432", `C:\Program Files`)
	t.Setenv("ProgramFiles", `c:\program files`)
	t.Setenv("ProgramFiles(x86)", `C:\Program Files (x86)`)
	if d := programDirs(); len(d) != 2 {
		t.Errorf("want the 64-bit and (x86) folders once each, got %v", d)
	}
}
