package main

// NotiBai's own alert sounds. They are computed here, so they carry the project's
// license and need no sound files or credits.

import (
	"bytes"
	"encoding/binary"
	"math"
	"unsafe"
)

const (
	pingRate = 44100
	// Some speakers sleep when idle and swallow the first second or so of a sound.
	// Near-silence ahead of the ding wakes them.
	pingLead    = 0.3 // seconds
	sndMemory   = 0x0004
	windowsPing = "windows" // the sound chosen in Windows
)

type note struct{ at, freq, decay, level float64 } // start in seconds, Hz, fade rate, loudness

type ding struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	notes []note
	over  float64 // loudness of the overtone that gives a sound its colour
	ratio float64 // the overtone's pitch, as a multiple of the note
}

var dings = []ding{
	{"chime", "Chime", []note{{0, 880, 5, .6}, {.16, 1318.5, 4, .6}}, .2, 2},
	{"bell", "Bell", []note{{0, 1046.5, 3, .7}}, .35, 2.76},
	{"marimba", "Marimba", []note{{0, 523.25, 9, .7}, {.12, 659.25, 9, .7}, {.24, 784, 7, .7}}, .25, 4},
	{"drop", "Drop", []note{{0, 1568, 10, .7}, {.11, 1046.5, 6, .7}}, .1, 2},
	{"pulse", "Pulse", []note{{0, 988, 12, .7}, {.18, 988, 12, .7}, {.36, 988, 8, .7}}, .3, 3},
}

var pingWavs = map[string][]byte{} // kept alive while Windows plays from them

// pickPing falls back to the first ding for an unknown choice.
func pickPing(saved string) string {
	if saved == windowsPing {
		return saved
	}
	for _, d := range dings {
		if d.ID == saved {
			return saved
		}
	}
	return dings[0].ID
}

func pingWav(id string) []byte {
	for _, d := range dings {
		if d.ID != id {
			continue
		}
		lead := int(pingLead * pingRate)
		samples := make([]int16, lead+pingRate) // one second of ding
		for i := range samples[:lead] {
			samples[i] = int16(i % 2) // far too quiet to hear
		}
		for i := range pingRate {
			t := float64(i) / pingRate
			v := 0.0
			for _, n := range d.notes {
				if s := t - n.at; s >= 0 {
					env := math.Min(s/.004, 1) * math.Exp(-n.decay*s) // soft start, natural fade
					v += n.level * env * (math.Sin(2*math.Pi*n.freq*s) + d.over*math.Sin(2*math.Pi*n.freq*d.ratio*s))
				}
			}
			v *= math.Min((1-t)/.05, 1) // no click at the end
			samples[lead+i] = int16(math.Max(-1, math.Min(1, v*.6)) * 32000)
		}
		var b bytes.Buffer
		le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
		size := uint32(len(samples) * 2)
		b.WriteString("RIFF")
		le(36 + size)
		b.WriteString("WAVEfmt ")
		le(uint32(16))
		le(uint16(1)) // PCM
		le(uint16(1)) // mono
		le(uint32(pingRate))
		le(uint32(pingRate * 2))
		le(uint16(2))
		le(uint16(16))
		b.WriteString("data")
		le(size)
		le(samples)
		return b.Bytes()
	}
	return nil
}

// playDing plays the chosen sound without waiting for it to finish.
func playDing(id string) bool {
	id = pickPing(id)
	if id == windowsPing {
		return playPing()
	}
	if pingWavs[id] == nil {
		pingWavs[id] = pingWav(id)
	}
	ok, _, _ := procPlaySound.Call(uintptr(unsafe.Pointer(&pingWavs[id][0])), 0, sndMemory|sndAsync|sndNoDefault)
	return ok != 0 || playPing()
}
