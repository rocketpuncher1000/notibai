package main

import (
	"encoding/binary"
	"testing"
)

func TestDingsAreValidAndAudible(t *testing.T) {
	if len(dings) < 5 {
		t.Fatal("want at least five dings")
	}
	for _, d := range dings {
		w := pingWav(d.ID)
		if string(w[:4]) != "RIFF" || int(binary.LittleEndian.Uint32(w[40:44])) != len(w)-44 {
			t.Fatal(d.ID, "bad header")
		}
		peak := 0
		for i := 44 + int(pingLead*pingRate)*2; i < len(w); i += 2 {
			v := int(int16(binary.LittleEndian.Uint16(w[i:])))
			peak = max(peak, v, -v)
		}
		if peak < 8000 || peak >= 32000 {
			t.Error(d.ID, "peak", peak)
		}
	}
	if pickPing("nope") != "chime" || pickPing("windows") != "windows" || pickPing("bell") != "bell" {
		t.Fatal("pickPing")
	}
}
