package main

import "testing"

func TestParsePlainText(t *testing.T) {
	ev := parseSendKeys("ab")
	if len(ev) != 4 {
		t.Fatalf("ingin 4 kejadian, dapat %d: %+v", len(ev), ev)
	}
	if ev[0].Rune != 'a' || ev[0].Up || !ev[1].Up || ev[2].Rune != 'b' {
		t.Fatalf("urutan salah: %+v", ev)
	}
}

func TestParseNamedAndRepeat(t *testing.T) {
	ev := parseSendKeys("{ENTER}{TAB 2}{F5}")
	// ENTER turun-naik, TAB 2x, F5
	if len(ev) != 8 {
		t.Fatalf("ingin 8 kejadian, dapat %d: %+v", len(ev), ev)
	}
	if ev[0].VK != vkReturn || ev[2].VK != vkTab || ev[6].VK != vkF1+4 {
		t.Fatalf("VK salah: %+v", ev)
	}
}

func TestParseModifiers(t *testing.T) {
	ev := parseSendKeys("^{s}%{TAB}")
	// Ctrl turun, s turun, s naik, Ctrl naik, Alt turun, TAB turun, TAB naik, Alt naik
	if len(ev) != 8 {
		t.Fatalf("ingin 8 kejadian, dapat %d: %+v", len(ev), ev)
	}
	if ev[0].VK != vkControl || ev[1].Rune != 's' || ev[3].VK != vkControl || !ev[3].Up {
		t.Fatalf("Ctrl+S salah: %+v", ev[:4])
	}
	if ev[4].VK != vkMenu || ev[5].VK != vkTab || ev[7].VK != vkMenu || !ev[7].Up {
		t.Fatalf("Alt+Tab salah: %+v", ev[4:])
	}
}

func TestParseGroupAndLiteral(t *testing.T) {
	ev := parseSendKeys("^(ab){+}{{}}")
	// grup: Ctrl a Ctrl-lepas Ctrl b Ctrl-lepas = 8; {+} = 2; {{} = 2; {}} = 2
	if len(ev) != 14 {
		t.Fatalf("ingin 14 kejadian, dapat %d: %+v", len(ev), ev)
	}
	if ev[8].Rune != '+' || ev[10].Rune != '{' || ev[12].Rune != '}' {
		t.Fatalf("harfiah salah: %+v", ev[8:])
	}
}
