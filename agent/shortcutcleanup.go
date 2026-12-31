package main

// Pembersihan shortcut Desktop lama: tiap versi membuat
// "Mouse Remote Betty v<versi>.lnk" sendiri, jadi tanpa pembersihan
// Desktop menumpuk shortcut versi lama (keluhan pemilik 2026-12-31).
// Sesudah shortcut versi ini berhasil dibuat, semua shortcut
// "Mouse Remote Betty v*.lnk" lain di Desktop dihapus — tinggal satu.

import "strings"

// isOldShortcutName melaporkan apakah nama berkas adalah shortcut
// Mouse Remote versi lain yang harus dihapus. keepName adalah nama
// shortcut versi ini yang dipertahankan.
func isOldShortcutName(name, keepName string) bool {
	if strings.EqualFold(name, keepName) {
		return false
	}
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "mouse remote betty v") &&
		strings.HasSuffix(lower, ".lnk")
}

// oldShortcutNames menyaring daftar nama berkas Desktop menjadi
// shortcut versi lama yang harus dihapus.
func oldShortcutNames(names []string, keepName string) []string {
	var out []string
	for _, n := range names {
		if isOldShortcutName(n, keepName) {
			out = append(out, n)
		}
	}
	return out
}
