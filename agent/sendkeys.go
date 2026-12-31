package main

import (
	"strconv"
	"strings"
)

// Parser sintaks SendKeys (sama seperti v3 yang memakai SendKeys.SendWait),
// diubah menjadi daftar kejadian tombol. Eksekusinya di main_windows.go.
// File ini bebas build-tag supaya bisa diuji di Linux.

// keyEvent: satu penekanan tombol.
// VK != 0  -> tombol virtual (ENTER, TAB, F1, modifier, ...)
// VK == 0  -> karakter Unicode biasa (Rune)
type keyEvent struct {
	VK   uint16
	Rune rune
	Up   bool // true = lepas tombol
}

const (
	vkBack    = 0x08
	vkTab     = 0x09
	vkReturn  = 0x0D
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12 // Alt
	vkPause   = 0x13
	vkCapital = 0x14
	vkEscape  = 0x1B
	vkSpace   = 0x20
	vkPrior   = 0x21 // PgUp
	vkNext    = 0x22 // PgDn
	vkEnd     = 0x23
	vkHome    = 0x24
	vkLeft    = 0x25
	vkUp      = 0x26
	vkRight   = 0x27
	vkDown    = 0x28
	vkInsert  = 0x2D
	vkDelete  = 0x2E
	vkNumLock = 0x90
	vkScroll  = 0x91
	vkF1      = 0x70
)

var namedKeys = map[string]uint16{
	"BACKSPACE": vkBack, "BS": vkBack, "BKSP": vkBack,
	"TAB":    vkTab,
	"ENTER":  vkReturn,
	"ESC":    vkEscape,
	"SPACE":  vkSpace,
	"PGUP":   vkPrior,
	"PGDN":   vkNext,
	"END":    vkEnd,
	"HOME":   vkHome,
	"LEFT":   vkLeft,
	"UP":     vkUp,
	"RIGHT":  vkRight,
	"DOWN":   vkDown,
	"INSERT": vkInsert, "INS": vkInsert,
	"DELETE": vkDelete, "DEL": vkDelete,
	"CAPSLOCK":   vkCapital,
	"NUMLOCK":    vkNumLock,
	"SCROLLLOCK": vkScroll,
	"BREAK":      vkPause,
	"SHIFT":      vkShift,
	"CTRL":       vkControl, "CONTROL": vkControl,
	"ALT": vkMenu,
}

// parseSendKeys mengubah teks sintaks SendKeys menjadi kejadian tombol.
// Didukung: karakter biasa, {ENTER} {TAB} {F5} dst, {ENTER 3} pengulangan,
// {{} {}} {+} {^} {%} {(} {)} untuk karakter harfiah, modifier + ^ %
// di depan satu karakter, satu {NAMA}, atau grup ^(abc).
func parseSendKeys(s string) []keyEvent {
	var out []keyEvent
	runes := []rune(s)
	i := 0
	var mods []uint16 // modifier yang menunggu tombol berikutnya

	press := func(ev keyEvent) {
		for _, m := range mods {
			out = append(out, keyEvent{VK: m})
		}
		out = append(out, ev)
		down := ev
		down.Up = true
		out = append(out, down)
		for j := len(mods) - 1; j >= 0; j-- {
			out = append(out, keyEvent{VK: mods[j], Up: true})
		}
		mods = nil
	}
	pressRune := func(r rune) {
		// Karakter yang di SendKeys berarti harfiah bila berdiri sendiri
		// tetap dikirim sebagai Unicode.
		press(keyEvent{Rune: r})
	}

	for i < len(runes) {
		c := runes[i]
		switch c {
		case '+':
			mods = append(mods, vkShift)
			i++
		case '^':
			mods = append(mods, vkControl)
			i++
		case '%':
			mods = append(mods, vkMenu)
			i++
		case '~':
			press(keyEvent{VK: vkReturn})
			i++
		case '(':
			// Grup: modifier berlaku untuk semua isi sampai ')'
			i++
			inner := ""
			depth := 1
			for i < len(runes) && depth > 0 {
				if runes[i] == '(' {
					depth++
				} else if runes[i] == ')' {
					depth--
					if depth == 0 {
						i++
						break
					}
				}
				inner += string(runes[i])
				i++
			}
			saved := mods
			mods = nil
			for _, ev := range parseSendKeys(inner) {
				if !ev.Up {
					for _, m := range saved {
						out = append(out, keyEvent{VK: m})
					}
				}
				out = append(out, ev)
				if ev.Up {
					for j := len(saved) - 1; j >= 0; j-- {
						out = append(out, keyEvent{VK: saved[j], Up: true})
					}
				}
			}
		case '{':
			// Cari penutup '}', khusus {{} dan {}}.
			if i+2 < len(runes) && runes[i+2] == '}' && (runes[i+1] == '{' || runes[i+1] == '}') {
				pressRune(runes[i+1])
				i += 3
				continue
			}
			end := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == '}' {
					end = j
					break
				}
			}
			if end < 0 {
				pressRune(c)
				i++
				continue
			}
			inside := strings.TrimSpace(string(runes[i+1 : end]))
			i = end + 1
			name := inside
			repeat := 1
			if fields := strings.Fields(inside); len(fields) == 2 {
				if n, err := strconv.Atoi(fields[1]); err == nil && n > 0 && n <= 1000 {
					name, repeat = fields[0], n
				}
			}
			upper := strings.ToUpper(name)
			if vk, ok := namedKeys[upper]; ok {
				for k := 0; k < repeat; k++ {
					press(keyEvent{VK: vk})
				}
			} else if len(upper) >= 2 && upper[0] == 'F' {
				if n, err := strconv.Atoi(upper[1:]); err == nil && n >= 1 && n <= 24 {
					for k := 0; k < repeat; k++ {
						press(keyEvent{VK: vkF1 + uint16(n-1)})
					}
				} else {
					for _, r := range "{" + inside + "}" {
						pressRune(r)
					}
				}
			} else if len([]rune(name)) == 1 {
				// {+} {^} {%} {(} {)} dan sejenisnya: harfiah
				for k := 0; k < repeat; k++ {
					pressRune([]rune(name)[0])
				}
			} else {
				// Nama tak dikenal: kirim apa adanya, jangan diam-diam hilang.
				for _, r := range "{" + inside + "}" {
					pressRune(r)
				}
			}
		default:
			pressRune(c)
			i++
		}
	}
	// Modifier menggantung tanpa tombol: tekan-lepas saja.
	for _, m := range mods {
		out = append(out, keyEvent{VK: m}, keyEvent{VK: m, Up: true})
	}
	return out
}
