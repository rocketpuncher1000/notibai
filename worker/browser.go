package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Browser is a place a task can be opened: the default browser or one profile.
type Browser struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	exe     string
	profile string
}

func detectBrowsers() []Browser {
	list := []Browser{{ID: "default", Name: "Default browser"}}
	local := os.Getenv("LOCALAPPDATA")
	for _, b := range []struct{ name, exe, data string }{
		{"Chrome", `Google\Chrome\Application\chrome.exe`, `Google\Chrome\User Data`},
		{"Edge", `Microsoft\Edge\Application\msedge.exe`, `Microsoft\Edge\User Data`},
		{"Brave", `BraveSoftware\Brave-Browser\Application\brave.exe`, `BraveSoftware\Brave-Browser\User Data`},
	} {
		exe := ""
		for _, base := range append(programDirs(), local) {
			if base == "" {
				continue
			}
			if p := filepath.Join(base, b.exe); fileExists(p) {
				exe = p
				break
			}
		}
		if exe == "" || local == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(local, b.data, "Local State"))
		if err != nil {
			continue
		}
		for _, p := range parseProfiles(raw) {
			list = append(list, Browser{ID: b.name + "/" + p[0], Name: b.name + " · " + p[1], exe: exe, profile: p[0]})
		}
	}
	return list
}

// programDirs lists the Program Files folders to look in. A 32-bit build on 64-bit Windows is told
// that ProgramFiles is the "(x86)" folder, so ProgramW6432 is read too to still find 64-bit apps.
func programDirs() []string {
	var out []string
	for _, key := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		v := os.Getenv(key)
		if v == "" {
			continue
		}
		seen := false
		for _, o := range out {
			seen = seen || strings.EqualFold(o, v)
		}
		if !seen {
			out = append(out, v)
		}
	}
	return out
}

// parseProfiles returns [directory, display name] pairs from a Chromium "Local State" file.
func parseProfiles(raw []byte) [][2]string {
	var s struct {
		Profile struct {
			InfoCache map[string]struct {
				Name string `json:"name"`
			} `json:"info_cache"`
		} `json:"profile"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	var out [][2]string
	for dir, p := range s.Profile.InfoCache {
		out = append(out, [2]string{dir, p.Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func findBrowser(list []Browser, id string) *Browser {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// openURL only opens github.com pages. No shell is involved.
func openURL(b Browser, url string) error {
	if !strings.HasPrefix(url, "https://github.com/") {
		return errors.New("not a github.com address")
	}
	var cmd *exec.Cmd
	if b.exe == "" {
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	} else {
		cmd = exec.Command(b.exe, "--profile-directory="+b.profile, url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
