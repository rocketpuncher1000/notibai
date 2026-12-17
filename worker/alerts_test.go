package main

import (
	"os"
	"testing"
)

// Plays the real sound, so it only runs when asked: NOTIBAI_LIVE_SOUND=1 go test -run PlayPing
func TestPlayPingLive(t *testing.T) {
	if os.Getenv("NOTIBAI_LIVE_SOUND") == "" {
		t.Skip("set NOTIBAI_LIVE_SOUND=1 to hear the ping")
	}
	if !playPing() {
		t.Error("Windows did not accept the sound")
	}
}
