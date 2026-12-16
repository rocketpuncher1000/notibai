package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func fakeApp(calls *[]string, open bool) herdrApp {
	return herdrApp{
		show: func() error { open = true; *calls = append(*calls, "show"); return nil },
		copy: func(s string) error { *calls = append(*calls, "copy "+s); return nil },
		run: func(a ...string) ([]byte, error) {
			*calls = append(*calls, strings.Join(a, " "))
			if !open {
				return nil, errors.New("no window")
			}
			if a[0] == "ls" {
				return []byte(`{"spaces":[{"id":"sp1","name":"acme/api #7"}]}`), nil
			}
			return []byte(`{"ok":true}`), nil
		},
	}
}

func TestAppOpensIssue(t *testing.T) {
	var calls []string
	url := "https://github.com/acme/api/issues/3"
	note, err := fakeApp(&calls, false).open(herdrTask{URL: url, Repo: "acme/api", Path: "C:/r", Trusted: true, Agent: "claude"})
	want := []string{"ls", "show", "ls", `do space.new {"argv":["claude"],"folder":"C:/r","name":"acme/api #3"}`, "copy " + url, "show"}
	if err != nil || strings.Join(calls, "|") != strings.Join(want, "|") || !strings.Contains(note, "Ctrl+V") {
		t.Fatal(note, err, calls)
	}
}

func TestAppReusesSpaceAndSkipsAgentForForks(t *testing.T) {
	var calls []string
	if _, err := fakeApp(&calls, true).open(herdrTask{URL: "https://github.com/acme/api/pull/7", Repo: "acme/api"}); err != nil || calls[1] != `do space.select {"id":"sp1"}` {
		t.Fatal(err, calls)
	}
	calls = nil
	note, err := fakeApp(&calls, true).open(herdrTask{URL: "https://github.com/acme/api/issues/9", Repo: "acme/api", Path: "C:/r", Agent: "claude"})
	if err != nil || !strings.Contains(note, "No agent") || strings.Contains(strings.Join(calls, "|"), "argv") {
		t.Fatal(note, err, calls)
	}
}

// Runs against the real herdr app only when asked: NOTIBAI_LIVE=<folder> go test -run Live
func TestAppLive(t *testing.T) {
	folder := os.Getenv("NOTIBAI_LIVE")
	if folder == "" {
		t.Skip("set NOTIBAI_LIVE to run")
	}
	h := newHerdrApp(herdrAppPath())
	h.copy = func(string) error { return nil } // leave the clipboard alone
	task := herdrTask{URL: "https://github.com/notibai/live-test/issues/1", Repo: "notibai/live-test", Path: folder, Trusted: true, Agent: os.Getenv("NOTIBAI_AGENT")}
	for range 2 {
		note, err := h.open(task)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(note)
	}
	spaces, err := h.spaces()
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	for _, s := range spaces {
		if s.Name == task.label() {
			made++
			if err := h.do("space.close", map[string]any{"id": s.ID, "confirmed": true}); err != nil {
				t.Error(err)
			}
		}
	}
	if made != 1 {
		t.Errorf("spaces made: %d", made)
	}
}
