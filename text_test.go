package main

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestTruncMiddle(t *testing.T) {
	cases := []struct {
		in string
		w  int
	}{
		{"/home/user/very/long/path/to/a/file.png", 24},
		{"/home/用户名/非常长的目录/文件.png", 18},
		{"short", 20},
	}
	for _, c := range cases {
		got := truncMiddle(c.in, c.w)
		if lipgloss.Width(got) > c.w {
			t.Errorf("truncMiddle(%q, %d) = %q (width %d)", c.in, c.w, got, lipgloss.Width(got))
		}
		if lipgloss.Width(c.in) > c.w && !containsEllipsis(got) {
			t.Errorf("truncMiddle(%q, %d) = %q, want ellipsis", c.in, c.w, got)
		}
	}
}

func containsEllipsis(s string) bool {
	for _, r := range s {
		if r == '…' {
			return true
		}
	}
	return false
}
