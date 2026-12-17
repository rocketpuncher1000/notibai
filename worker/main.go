// Command notibai-worker does GitHub sync, repo scanning and ranking.
// It reads one JSON command per line on stdin and writes one JSON event per line on stdout.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type command struct {
	Cmd      string   `json:"cmd"`
	Token    string   `json:"token"`
	ID       string   `json:"id"`
	Browser  string   `json:"browser"`
	Folders  []string `json:"folders"`
	ClientID string   `json:"clientId"`
	On       bool     `json:"on"`
	Agent    string   `json:"agent"`
	Tool     string   `json:"tool"`
	Ping     string   `json:"ping"`
	Hours    int      `json:"hours"`   // snooze length
	Repo     string   `json:"repo"`    // owner/repo to mute or unmute
	Folder   string   `json:"folder"`  // a folder from Settings, for setTodos
	Version  string   `json:"version"` // this app's version, for checkUpdate
}

type app struct {
	cfg      Config
	gh       *Client
	repos    []Repo
	items    []Item
	browsers []Browser
	lastSync time.Time
	err      string
	pending  string // task waiting for a browser choice
	syncing  bool
	scanning bool
	rescan   bool            // folders changed during a scan
	gen      int             // bumped on sign-in and sign-out so stale syncs are dropped
	seen     map[string]bool // review requests already known; nil until the first sync
	out      *json.Encoder

	device      *deviceCode // a GitHub sign-in in progress
	cancelLogin context.CancelFunc
	logins      chan loginResult
	limited     bool // GitHub had more than the last sync read
	hasGh       bool // GitHub CLI is installed
	retried     bool // one token renewal was tried since the last good sync

	update  updateInfo
	updated chan updateInfo

	pre     []prereq
	opening string // task being opened in herdr
	notice  string
	opened  chan herdrDone
}

type herdrDone struct {
	id, workspace, notice string
	err                   error
}

type loginResult struct {
	code   string
	tokens tokens
	err    error
}

type syncResult struct {
	gen  int
	res  Result
	took []Repo
}

func main() {
	a := &app{cfg: loadConfig(), browsers: detectBrowsers(), out: json.NewEncoder(os.Stdout), logins: make(chan loginResult), opened: make(chan herdrDone), updated: make(chan updateInfo), hasGh: ghAvailable()}

	cmds := make(chan command)
	go func() {
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(make([]byte, 64*1024), 1<<20)
		for in.Scan() {
			var c command
			if json.Unmarshal(in.Bytes(), &c) == nil {
				cmds <- c
			}
		}
		close(cmds) // the app has gone away
	}()

	synced := make(chan syncResult)
	scanned := make(chan []Repo)
	a.pre = prerequisites()
	if a.accepted() {
		a.restore()
	}

	startScan := func() {
		if !a.accepted() {
			return
		}
		if a.scanning {
			a.rescan = true
			return
		}
		a.scanning = true
		folders := append([]string(nil), a.cfg.Folders...)
		go func() { scanned <- scanRepos(folders) }()
	}
	startSync := func() {
		if a.gh == nil || a.syncing {
			return
		}
		a.syncing = true
		gh, gen, repos := a.gh, a.gen, append([]Repo(nil), a.repos...)
		gh.NewPRs = nil
		if !a.cfg.NewPRsOff {
			gh.NewPRs = cloneSlugs(repos)
		}
		scanTodos := map[string]bool{}
		for k, v := range a.cfg.Todos {
			scanTodos[k] = v
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			refreshBranches(repos)
			res := gh.Fetch(ctx)
			refreshChanges(repos, res.Tasks)
			refreshStatus(repos, res.Tasks)
			refreshTodos(repos, scanTodos)
			synced <- syncResult{gen, res, repos}
		}()
	}

	poll := time.NewTimer(time.Hour)
	every := time.NewTicker(5 * time.Minute)
	startScan()

	for {
		select {
		case c, ok := <-cmds:
			if !ok {
				return
			}
			a.handle(c, startScan, startSync)
		case u := <-a.updated:
			a.update = u
			a.emit()
		case d := <-a.opened:
			a.opening, a.notice = "", d.notice
			if d.err != nil {
				a.notice = d.err.Error()
			} else if d.workspace != "" {
				a.cfg.Spaces[d.id] = d.workspace
				a.save()
			}
			a.emit()
		case l := <-a.logins:
			if a.device == nil || a.device.DeviceCode != l.code {
				continue // cancelled or replaced
			}
			a.stopLogin()
			if l.err == nil {
				l.err = a.connect(l.tokens.Access, l.tokens.Refresh, "")
			}
			if l.err != nil {
				a.err = l.err.Error()
			}
			a.emit()
			startSync()
		case repos := <-scanned:
			a.scanning = false
			a.repos = repos
			if a.rescan {
				a.rescan = false
				startScan()
			}
			a.emit()
			startSync()
		case r := <-synced:
			a.syncing = false
			if r.gen != a.gen {
				startSync()
				continue
			}
			if r.res.Expired && !a.retried {
				a.retried = true
				if a.renew() {
					startSync()
					continue
				}
			}
			if r.res.OK {
				a.retried = false
			}
			a.apply(r)
			a.emit()
			poll.Reset(r.res.Interval)
		case <-poll.C:
			startSync()
		case <-every.C:
			startScan()
		}
	}
}

func (a *app) handle(c command, startScan, startSync func()) {
	if !a.accepted() && c.Cmd != "init" && c.Cmd != "recheck" && c.Cmd != "accept" {
		return // nothing runs before the terms are accepted
	}
	switch c.Cmd {
	case "init":
	case "wipe":
		if err := wipe(); err != nil {
			a.err = "Could not delete your data: " + err.Error()
			break
		}
		a.stopLogin()
		a.reset()
		a.gh, a.cfg = nil, emptyConfig()
		a.out.Encode(map[string]string{"type": "wiped"})
		return
	case "recheck":
		a.pre = prerequisites()
	case "accept":
		if a.accepted() {
			break
		}
		a.cfg.Terms = termsVersion
		a.save()
		a.restore()
		startScan()
		startSync()
	case "setToken":
		if err := a.connect(strings.TrimSpace(c.Token), "", ""); err != nil {
			a.err = err.Error()
			break
		}
		startSync()
	case "useGh":
		token, err := ghToken()
		if err == nil {
			err = a.connect(token, "", "gh")
		}
		if err != nil {
			a.err = err.Error()
			break
		}
		startSync()
	case "login":
		if err := a.login(strings.TrimSpace(c.ClientID)); err != nil {
			a.err = err.Error()
			break
		}
		// One click: the code is on the clipboard and GitHub's page is open.
		// If either fails, the code and an open button are still on screen.
		copyText(a.device.UserCode)
		a.openLoginPage()
	case "cancelLogin":
		a.stopLogin()
	case "openLogin":
		a.openLoginPage()
	case "signOut":
		if err := errors.Join(forget(account), forget(refreshAccount)); err != nil {
			a.err = "Could not remove the saved sign-in: " + err.Error()
			break
		}
		a.cfg.Auth = ""
		a.save()
		a.stopLogin()
		a.reset()
		a.gh = nil
	case "setFolders":
		a.cfg.Folders = c.Folders
		kept := map[string]bool{}
		for _, f := range c.Folders { // a removed folder forgets its TODO setting
			if a.cfg.Todos[folderKey(f)] {
				kept[folderKey(f)] = true
			}
		}
		a.cfg.Todos = kept
		a.save()
		startScan()
	case "setTodos":
		for _, f := range a.cfg.Folders {
			if folderKey(f) == folderKey(c.Folder) {
				if c.On {
					a.cfg.Todos[folderKey(f)] = true
				} else {
					delete(a.cfg.Todos, folderKey(f))
					a.dropTodos(f)
				}
				a.save()
				startSync() // scan or clear straight away instead of at the next poll
			}
		}
	case "setBrowser":
		if findBrowser(a.browsers, c.Browser) == nil {
			break
		}
		a.cfg.Browser = c.Browser
		a.save()
		if a.pending != "" {
			a.open(a.pending)
			a.pending = ""
		}
	case "cancelOpen":
		a.pending = ""
	case "openIn":
		a.openIn(c.ID, c.Tool)
	case "setTool":
		if c.Tool != "" && pickTool(c.Tool, installedTools()) == c.Tool {
			a.cfg.Tool = c.Tool
			a.save()
		}
	case "setAgent":
		if c.Agent == "claude" || c.Agent == "codex" || c.Agent == "none" {
			a.cfg.Agent = c.Agent
			a.save()
		}
	case "dismissNotice":
		a.notice = ""
	case "setToasts":
		a.cfg.ToastsOff = !c.On
		a.save()
	case "setSound":
		a.cfg.SoundOff = !c.On
		a.save()
	case "setNewPRs":
		a.cfg.NewPRsOff = !c.On
		a.save()
		startSync()
	case "setPopup":
		a.cfg.PopupOff = !c.On
		a.save()
	case "setPing":
		a.cfg.Ping = pickPing(c.Ping)
		a.save()
		playDing(a.cfg.Ping) // so the choice can be heard
	case "testSound":
		if !playDing(a.cfg.Ping) {
			a.notice = "Windows could not play a sound."
		}
	case "open":
		if a.cfg.Browser == "" || findBrowser(a.browsers, a.cfg.Browser) == nil {
			a.pending = c.ID
		} else {
			a.open(c.ID)
		}
	case "checkUpdate":
		if a.update.State == "checking" {
			break
		}
		a.update = updateInfo{State: "checking", Current: c.Version}
		go func(v string) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			a.updated <- checkUpdate(ctx, &http.Client{}, v)
		}(c.Version)
	case "openReleases":
		url := a.update.URL
		if url == "" {
			url = releasesPage
		}
		b := Browser{} // the Windows default browser, unless one was chosen for tasks
		if f := findBrowser(a.browsers, a.cfg.Browser); f != nil {
			b = *f
		}
		if err := openURL(b, url); err != nil {
			a.err = "Could not open the browser: " + err.Error()
		}
	case "pin":
		if a.cfg.Pinned[c.ID] {
			delete(a.cfg.Pinned, c.ID)
		} else {
			a.cfg.Pinned[c.ID] = true
		}
		a.save()
	case "snooze":
		hours := c.Hours
		if hours <= 0 || hours > 24*14 {
			hours = 4
		}
		a.cfg.Snoozed[c.ID] = time.Now().Add(time.Duration(hours) * time.Hour)
		a.save()
	case "undo": // brings back one task that was marked done or snoozed
		delete(a.cfg.Done, c.ID)
		delete(a.cfg.Snoozed, c.ID)
		a.save()
	case "mute":
		if repo := strings.ToLower(strings.TrimSpace(c.Repo)); repo != "" {
			a.cfg.Muted[repo] = true
			a.save()
		}
	case "unmute":
		delete(a.cfg.Muted, strings.ToLower(strings.TrimSpace(c.Repo)))
		a.save()
	case "done":
		for _, it := range a.items {
			if it.ID == c.ID {
				a.cfg.Done[c.ID] = it.Updated
			}
		}
		a.save()
	case "restore":
		clear(a.cfg.Done)
		clear(a.cfg.Snoozed)
		a.save()
	case "refresh":
		startScan()
		startSync()
	}
	a.emit()
}

// dropTodos forgets the notes already read for clones found in one folder.
func (a *app) dropTodos(folder string) {
	paths := map[string]bool{}
	for i := range a.repos {
		if folderKey(a.repos[i].Root) == folderKey(folder) {
			a.repos[i].Todos = nil
			paths[a.repos[i].Path] = true
		}
	}
	for i := range a.items {
		if paths[a.items[i].Path] {
			a.items[i].Todos = nil
		}
	}
}

// restore picks up the sign-in from last time.
func (a *app) restore() {
	if a.cfg.Auth == "gh" {
		t, err := ghToken()
		if err != nil {
			a.err = err.Error()
			return
		}
		a.gh = NewClient(t)
	} else if t := secret(account); t != "" {
		a.gh = NewClient(t)
	}
}

// connect checks a token and makes it the current sign-in.
func (a *app) connect(token, refresh, mode string) error {
	gh := NewClient(token)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := gh.Verify(ctx); err != nil {
		return err
	}
	if mode == "gh" {
		if err := errors.Join(forget(account), forget(refreshAccount)); err != nil {
			return err
		}
	} else if err := saveTokens(token, refresh); err != nil {
		return fmt.Errorf("Could not save the sign-in in Windows Credential Manager: %w", err)
	}
	a.stopLogin()
	a.reset()
	a.gh = gh
	a.cfg.Auth = mode
	a.save()
	return nil
}

// renew gets a fresh token after GitHub rejects the current one.
func (a *app) renew() bool {
	var token string
	var err error
	if a.cfg.Auth == "gh" {
		token, err = ghToken()
	} else {
		refresh := secret(refreshAccount)
		if refresh == "" {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var t tokens
		if t, err = refreshTokens(ctx, a.clientID(), refresh); err == nil {
			token, err = t.Access, saveTokens(t.Access, t.Refresh)
		}
	}
	if err != nil {
		return false
	}
	a.gh = NewClient(token)
	return true
}

func (a *app) clientID() string {
	if a.cfg.ClientID != "" {
		return a.cfg.ClientID
	}
	return defaultClientID
}

func (a *app) login(clientID string) error {
	if clientID != "" {
		a.cfg.ClientID = clientID
		a.save()
	}
	id := a.clientID()
	if id == "" {
		return errors.New("Enter the OAuth app client ID first.")
	}
	a.stopLogin()
	a.err = ""
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	d, err := startDevice(ctx, id)
	if err != nil {
		return err
	}
	wait, stop := context.WithTimeout(context.Background(), time.Duration(max(d.ExpiresIn, 60))*time.Second)
	a.device, a.cancelLogin = &d, stop
	go func() {
		t, err := waitDevice(wait, id, d, time.Second)
		if errors.Is(wait.Err(), context.Canceled) {
			return
		}
		a.logins <- loginResult{d.DeviceCode, t, err}
	}()
	return nil
}

func (a *app) openLoginPage() {
	if a.device == nil {
		return
	}
	b := findBrowser(a.browsers, a.cfg.Browser)
	if b == nil {
		b = &a.browsers[0]
	}
	if err := openURL(*b, a.device.URL); err != nil {
		a.err = "Could not open the browser: " + err.Error()
	}
}

func (a *app) stopLogin() {
	if a.cancelLogin != nil {
		a.cancelLogin()
	}
	a.device, a.cancelLogin = nil, nil
}

func (a *app) accepted() bool { return a.cfg.Terms == termsVersion }

func (a *app) reset() {
	a.gen++
	a.items, a.seen, a.err, a.pending, a.lastSync, a.limited = nil, nil, "", "", time.Time{}, false
}

func (a *app) apply(r syncResult) {
	a.err = strings.Join(r.res.Errors, " ")
	if len(r.res.Errors) == 0 {
		a.lastSync = time.Now()
	}
	// Keep the scan's repo list, but take the branches and changed files read during this sync.
	took := map[string]Repo{}
	for _, repo := range r.took {
		took[repo.Path] = repo
	}
	for i := range a.repos {
		if t, ok := took[a.repos[i].Path]; ok {
			a.repos[i].Branch, a.repos[i].Changed, a.repos[i].Todos = t.Branch, t.Changed, t.Todos
			a.repos[i].Status = t.Status
		}
	}
	if !r.res.OK {
		return // keep what we had
	}
	a.limited = r.res.Limited
	a.items = Rank(r.res.Tasks, a.repos)

	fresh, current := newAlerts(a.items, a.seen, a.cfg, time.Now())
	a.seen = current
	if len(fresh) > 0 {
		if !a.cfg.SoundOff {
			playDing(a.cfg.Ping)
		}
		a.out.Encode(alertMessage(fresh, a.cfg))
	}
}

func (a *app) open(id string) {
	b := findBrowser(a.browsers, a.cfg.Browser)
	for _, it := range a.items {
		if it.ID == id && b != nil {
			if err := openURL(*b, it.URL); err != nil {
				a.err = "Could not open the browser: " + err.Error()
			}
			return
		}
	}
}

// herdrAvailable is true for the desktop app or the terminal herdr.
func herdrAvailable() bool { return herdrAppPath() != "" || herdrPath() != "" }

func (a *app) openIn(id, tool string) {
	list := installedTools()
	if a.opening != "" {
		return
	}
	if tool == "" {
		tool = pickTool(a.cfg.Tool, list)
	}
	if pickTool(tool, list) != tool || tool == "" {
		a.notice = "That tool is not installed."
		return
	}
	for _, it := range a.items {
		if it.ID != id {
			continue
		}
		if it.Path == "" {
			a.notice = "No local clone of " + it.Repo + " found. In Settings, add the folder that holds it, then try again."
			return
		}
		t := herdrTask{
			URL: it.URL, Repo: it.Repo, Path: it.Path, Branch: it.branch,
			// A pull request is trusted only when its branch is known to be in the same repository.
			Trusted: !pullNumber.MatchString(it.URL) || strings.EqualFold(it.headRepo, it.Repo),
			Agent:   a.cfg.Agent,
			Known:   a.cfg.Spaces[id],
		}
		if t.Agent == "none" {
			t.Agent = ""
		}
		a.opening, a.notice = id, "Opening…"
		go func() {
			var ws, note string
			var err error
			switch {
			case tool == "vscode":
				note, err = newVSCode(vscodePath()).open(t)
			case tool == "orca":
				note, err = newOrca(orcaPath()).open(t)
			case herdrAppPath() != "": // the app and the terminal herdr do not share terminals
				note, err = newHerdrApp(herdrAppPath()).open(t)
			default:
				ws, note, err = newHerdr(herdrPath()).open(t)
			}
			a.opened <- herdrDone{id, ws, note, err}
		}()
	}
}

func (a *app) save() {
	if err := saveConfig(a.cfg); err != nil {
		a.err = "Could not save settings: " + err.Error()
	}
}

func (a *app) emit() {
	login := ""
	if a.gh != nil {
		login = a.gh.Login
	}
	last := ""
	if !a.lastSync.IsZero() {
		last = a.lastSync.Format(time.RFC3339)
	}
	tools := installedTools()
	code := ""
	if a.device != nil {
		code = a.device.UserCode
	}
	now := time.Now()
	muted := make([]string, 0, len(a.cfg.Muted))
	for repo := range a.cfg.Muted {
		muted = append(muted, repo)
	}
	sort.Strings(muted)
	todoFolders := []string{}
	for _, f := range a.cfg.Folders {
		if a.cfg.Todos[folderKey(f)] {
			todoFolders = append(todoFolders, f)
		}
	}
	a.out.Encode(map[string]any{
		"type":        "state",
		"code":        code,
		"accepted":    a.accepted(),
		"prereqs":     a.pre,
		"tools":       tools,
		"tool":        pickTool(a.cfg.Tool, tools),
		"agent":       a.cfg.Agent,
		"notice":      a.notice,
		"gh":          a.hasGh,
		"clientId":    a.clientID(),
		"viaGh":       a.cfg.Auth == "gh",
		"signedIn":    a.gh != nil,
		"login":       login,
		"items":       Visible(a.items, a.cfg, now),
		"hidden":      CountHidden(a.items, a.cfg, now),
		"muted":       muted,
		"todoFolders": todoFolders,
		"folders":     append([]string{}, a.cfg.Folders...),
		"repos":       len(a.repos),
		"scanning":    a.scanning,
		"syncing":     a.syncing,
		"browsers":    a.browsers,
		"browser":     a.cfg.Browser,
		"update":      a.update,
		"toasts":      !a.cfg.ToastsOff,
		"sound":       !a.cfg.SoundOff,
		"popup":       !a.cfg.PopupOff,
		"ping":        pickPing(a.cfg.Ping),
		"pings":       dings,
		"newPrs":      !a.cfg.NewPRsOff,
		"lastSync":    last,
		"error":       a.err,
		"limited":     a.limited,
		"asking":      a.pending != "",
	})
}
