package main

import (
	"fmt"
	"os"
	"path/filepath"

	// Imported before bubbletea so its init runs first and pins the terminal
	// background before bubbletea's init queries the terminal.
	_ "file-tui/internal/boot"

	tea "github.com/charmbracelet/bubbletea"
)

const version = "0.2.0"

func main() {
	initial := ""
	target := ""
	configPath := ""
	createConfig := false
	presetName := ""
	stopFlags := false
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !stopFlags && a == "--" {
			stopFlags = true
			continue
		}
		if !stopFlags && len(a) > 0 && a[0] == '-' {
			switch a {
			case "-h", "--help":
				printHelp()
				return
			case "-v", "--version":
				fmt.Println("file-tui " + version)
				return
			case "-c", "--config":
				if i+1 < len(args) {
					configPath = args[i+1]
					i++
				} else {
					fmt.Fprintln(os.Stderr, "file-tui: --config requires a path")
					os.Exit(2)
				}
			case "--create-config":
				createConfig = true
			case "--preset":
				if i+1 < len(args) {
					presetName = args[i+1]
					i++
				} else {
					fmt.Fprintln(os.Stderr, "file-tui: --preset requires a name")
					os.Exit(2)
				}
			case "-t", "--to":
				if i+1 < len(args) {
					target = args[i+1]
					i++
				} else {
					fmt.Fprintln(os.Stderr, "file-tui: --to requires a format")
					os.Exit(2)
				}
			default:
				fmt.Fprintf(os.Stderr, "unknown flag: %s\n", a)
				os.Exit(2)
			}
			continue
		}
		if initial == "" {
			initial = a
		} else if target == "" {
			target = a
		} else {
			fmt.Fprintf(os.Stderr, "file-tui: unexpected argument %q\n", a)
			os.Exit(2)
		}
	}

	// Handle --create-config early
	if createConfig {
		dir, err := EnsureConfigDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, "file-tui:", err)
			os.Exit(1)
		}
		path := filepath.Join(dir, "config.toml")
		if err := WriteDefaultConfig(path); err != nil {
			fmt.Fprintln(os.Stderr, "file-tui:", err)
			os.Exit(1)
		}
		fmt.Println("Created default config at:", path)
		return
	}

	// Load configuration
	cfg, err := LoadConfig(configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "file-tui: config error:", err)
		os.Exit(1)
	}

	// Resolve preset if specified
	var preset *PresetConfig
	if presetName != "" {
		if p, ok := cfg.Presets[presetName]; ok {
			preset = &p
		} else {
			fmt.Fprintf(os.Stderr, "file-tui: preset %q not found\n", presetName)
			os.Exit(1)
		}
	}

	tools := probeTools()
	if target != "" {
		if initial == "" {
			fmt.Fprintln(os.Stderr, "file-tui: no input file given")
			os.Exit(2)
		}
		if err := runHeadless(initial, target, tools, cfg, preset); err != nil {
			fmt.Fprintln(os.Stderr, "file-tui:", err)
			os.Exit(1)
		}
		return
	}
	m := newModel(initial, tools, cfg, preset)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	m.send = p.Send
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "file-tui:", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println("file-tui — convert a dropped or passed file")
	fmt.Println()
	fmt.Println("usage: file-tui [flags] [file] [format]")
	fmt.Println()
	fmt.Println("examples:")
	fmt.Println("  file-tui                      open the picker")
	fmt.Println("  file-tui photo.png            open a file in the picker")
	fmt.Println("  file-tui photo.png webp       convert directly, print output path")
	fmt.Println("  file-tui video.mkv -t mp4     same, with an explicit flag")
	fmt.Println()
	fmt.Println("flags:")
	fmt.Println("  -h, --help            show this help")
	fmt.Println("  -v, --version         print version")
	fmt.Println("  -t, --to FORMAT       output format for direct conversion")
	fmt.Println("  -c, --config PATH     use config file at PATH")
	fmt.Println("      --create-config   create default config file and exit")
	fmt.Println("      --preset NAME     use named conversion preset")
	fmt.Println("      --                end of flags")
	fmt.Println()
	fmt.Println("Config file: ~/.config/file-tui/config.toml (or XDG_CONFIG_HOME)")
	fmt.Println("Run 'file-tui --create-config' to generate a default config.")
}
