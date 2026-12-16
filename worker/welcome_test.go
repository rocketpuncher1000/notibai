package main

import (
	"encoding/json"
	"io"
	"testing"
)

func TestWelcomeIsShownOnce(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	a := &app{cfg: loadConfig(), out: json.NewEncoder(io.Discard)}
	scans := 0
	run := func() { scans++ }

	a.handle(command{Cmd: "setFolders", Folders: []string{"x"}}, run, run)
	if len(a.cfg.Folders) != 0 || scans != 0 {
		t.Fatal("something ran before the terms were accepted")
	}
	a.handle(command{Cmd: "accept"}, run, run)

	// The next start reads the saved file.
	again := &app{cfg: loadConfig()}
	if !again.accepted() {
		t.Fatal("welcome would be shown again")
	}
}
