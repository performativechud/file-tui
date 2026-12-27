package main

import (
	"strings"
	"testing"
)

func TestResolveTarget(t *testing.T) {
	tools := fakeTools()

	for _, want := range []string{"jpg", ".JPG", "jpeg"} {
		got, _, err := resolveTarget(kindOf("png"), tools, want)
		if err != nil {
			t.Fatalf("%q: %v", want, err)
		}
		if got.Ext != "jpg" {
			t.Errorf("%q resolved to %q, want jpg", want, got.Ext)
		}
	}

	got, _, err := resolveTarget(kindOf("zip"), tools, "tgz")
	if err != nil || got.Ext != "tar.gz" {
		t.Fatalf("tgz: got %q err %v", got.Ext, err)
	}

	_, _, err = resolveTarget(kindOf("png"), tools, "mp4")
	if err == nil || !strings.Contains(err.Error(), "available:") {
		t.Fatalf("invalid target should list what is possible, got %v", err)
	}
}
