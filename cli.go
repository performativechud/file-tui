package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// targetAliases maps common spellings to the canonical output extension.
var targetAliases = map[string]string{
	"jpeg":     "jpg",
	"tif":      "tiff",
	"htm":      "html",
	"markdown": "md",
	"text":     "txt",
	"tgz":      "tar.gz",
	"txz":      "tar.xz",
	"tzst":     "tar.zst",
	"tbz2":     "tar.bz2",
}

// resolveTarget finds the conversion target named by want for a source kind.
func resolveTarget(kind Kind, tools *Tools, want string) (Target, []Target, error) {
	want = strings.ToLower(strings.TrimSpace(want))
	want = strings.TrimLeft(want, ".")
	if alias, ok := targetAliases[want]; ok {
		want = alias
	}
	all := targetsFor(kind, tools)
	for _, t := range all {
		if strings.EqualFold(t.Ext, want) {
			return t, all, nil
		}
	}
	var names []string
	for _, t := range all {
		if ok, _ := t.Available(tools); ok {
			names = append(names, t.Ext)
		}
	}
	sort.Strings(names)
	hint := "none"
	if len(names) > 0 {
		hint = strings.Join(names, " ")
	}
	return Target{}, all, fmt.Errorf("cannot convert %s to .%s — available: %s",
		strings.ToLower(kind.Label), want, hint)
}

// runHeadless converts one file without starting the TUI.
func runHeadless(src, want string, tools *Tools, cfg *Config, preset *PresetConfig) error {
	p, err := resolvePath(src)
	if err != nil {
		return err
	}
	kind, err := detectFile(p)
	if err != nil {
		return err
	}
	t, _, err := resolveTarget(kind, tools, want)
	if err != nil {
		return err
	}
	if ok, reason := t.Available(tools); !ok {
		return fmt.Errorf("%s target is unavailable: %s", t.Label, reason)
	}

	out, base := planFor(p, t, cfg)
	stderrTTY := isCharDevice(os.Stderr)
	if stderrTTY {
		fmt.Fprintf(os.Stderr, "converting %s → %s\n", filepath.Base(p), t.Label)
	}

	res, err := convert(context.Background(), p, kind, t, out, base, func(pr Progress) {
		if !stderrTTY || pr.Percent < 0 {
			return
		}
		fmt.Fprintf(os.Stderr, "\r\033[K  %s %3d%%", progressBar(pr.Percent, 24), pr.Percent)
	}, cfg, preset)
	if err != nil {
		if stderrTTY {
			fmt.Fprint(os.Stderr, "\r\033[K")
		}
		return err
	}
	if stderrTTY {
		fmt.Fprintf(os.Stderr, "\r\033[K  ✓ %s · %s · %s\n",
			filepath.Base(res.Out), humanSize(res.Size), res.Elapsed.Round(10*time.Millisecond))
	}

	if t.Multi {
		paths, _ := filepath.Glob(base + "-*." + t.Ext)
		sort.Strings(paths)
		for _, q := range paths {
			fmt.Println(q)
		}
		return nil
	}
	// stdout stays machine-readable: just the output path.
	fmt.Println(res.Out)
	return nil
}

func isCharDevice(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
