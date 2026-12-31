package main

import "testing"

func TestTitleMatches(t *testing.T) {
	cases := []struct {
		query, title string
		want         bool
	}{
		{"mouse remote", "Mouse Remote Betty v4.7", true},
		{"MOUSE REMOTE BETTY", "Mouse Remote Betty v4.7", true},
		{"  mouse  ", "Mouse Remote Betty v4.7", true},
		{"", "Mouse Remote Betty v4.7", false},
		{"   ", "Mouse Remote Betty v4.7", false},
		{"chrome", "Mouse Remote Betty v4.7", false},
		{"mouse remote betty v4.7", "Mouse Remote Betty v4.7", true},
	}
	for _, c := range cases {
		if got := titleMatches(c.query, c.title); got != c.want {
			t.Errorf("titleMatches(%q, %q) = %v, mau %v", c.query, c.title, got, c.want)
		}
	}
}
