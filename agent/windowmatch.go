package main

import "strings"

// titleMatches melaporkan apakah judul jendela cocok dengan kata kunci
// /focus (tidak peka huruf besar/kecil, kata kunci boleh sebagian judul).
// Dipisah dari main_windows.go supaya bisa diuji di Linux.
func titleMatches(query, title string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	return strings.Contains(strings.ToLower(title), q)
}
