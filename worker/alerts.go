package main

import (
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// alertKind is true for the tasks that ask something of you: review requests anywhere,
// and mentions and assignments in repositories cloned on this computer.
func alertKind(it Item) bool {
	switch it.Kind {
	case "review":
		return true
	case "mention", "assigned":
		return it.Local
	}
	return false
}

// newAlerts returns the tasks that appeared since the last sync and are worth an alert,
// most important first, along with the set to remember for next time. Nothing is returned
// on the first sync after sign-in, so opening the app does not ring for old tasks.
func newAlerts(items []Item, seen map[string]bool, cfg Config, now time.Time) ([]Item, map[string]bool) {
	current := map[string]bool{}
	var fresh []Item
	for _, it := range items {
		if !alertKind(it) {
			continue
		}
		current[it.ID] = true
		if seen != nil && !seen[it.ID] && !isMuted(it, cfg) && !isHidden(it, cfg, now) {
			fresh = append(fresh, it)
		}
	}
	return fresh, current
}

// alertMessage is what the app shell shows: a Windows toast, a sound and the widget pop-up,
// each only if its setting is on.
func alertMessage(fresh []Item, cfg Config) map[string]any {
	top := fresh[0]
	title, body := top.Reason, top.Repo+": "+top.Title
	if len(fresh) > 1 {
		title, body = strconv.Itoa(len(fresh))+" new tasks need you", top.Reason+": "+body
	}
	return map[string]any{
		"type": "alert", "id": top.ID, "count": len(fresh), "title": title, "body": body,
		"toast": !cfg.ToastsOff, "popup": !cfg.PopupOff,
	}
}

var (
	winmm         = syscall.NewLazyDLL("winmm.dll")
	user32        = syscall.NewLazyDLL("user32.dll")
	procPlaySound = winmm.NewProc("PlaySoundW")
	procBeep      = user32.NewProc("MessageBeep")
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndAlias     = 0x10000
)

// playPing plays the sound the person chose in Windows for notifications, without waiting
// for it to finish. If that sound is missing, it falls back to the standard system beep.
// It returns false if neither could be played.
func playPing() bool {
	name, err := syscall.UTF16PtrFromString("Notification.Default")
	if err == nil {
		if ok, _, _ := procPlaySound.Call(uintptr(unsafe.Pointer(name)), 0, sndAlias|sndAsync|sndNoDefault); ok != 0 {
			return true
		}
	}
	ok, _, _ := procBeep.Call(0x40) // MB_ICONASTERISK
	return ok != 0
}
