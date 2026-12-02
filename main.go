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

const version = "0.1.0"

func main() {
	initial := ""
	configPath := ""
	createConfig := false
	presetName := ""
	stopFlags := false

	for _, a := range os.Args[1:] {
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
				// Next argument is the config path
				// We'll handle this after the loop
			case "--create-config":
				createConfig = true
			case "--preset":
				// Next argument is the preset name
			default:
				fmt.Fprintf(os.Stderr, "unknown flag: %s\n", a)
				os.Exit(2)
			}
			continue
		}
		// Handle flag arguments
		if len(os.Args) > 1 {
			// We'll parse properly below
		}
		if initial == "" {
			initial = a
		}
	}

	// Proper flag parsing with argument consumption
	initial = ""
	configPath = ""
	createConfig = false
	presetName = ""
	stopFlags = false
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
			default:
				fmt.Fprintf(os.Stderr, "unknown flag: %s\n", a)
				os.Exit(2)
			}
			continue
		}
		if initial == "" {
			initial = a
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

	// Apply preset if specified
	if presetName != "" {
		if p, ok := cfg.Presets[presetName]; ok {
			// TODO: apply preset to initial file processing
			_ = p
		} else {
			fmt.Fprintf(os.Stderr, "file-tui: preset %q not found\n", presetName)
			os.Exit(1)
		}
	}

	tools := probeTools()
	m := newModel(initial, tools, cfg)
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
	fmt.Println("usage: file-tui [flags] [file]")
	fmt.Println()
	fmt.Println("flags:")
	fmt.Println("  -h, --help            show this help")
	fmt.Println("  -v, --version         print version")
	fmt.Println("  -c, --config PATH     use config file at PATH")
	fmt.Println("      --create-config   create default config file and exit")
	fmt.Println("      --preset NAME     use named conversion preset")
	fmt.Println("      --                end of flags")
	fmt.Println()
	fmt.Println("Config file: ~/.config/file-tui/config.toml (or XDG_CONFIG_HOME)")
	fmt.Println("Run 'file-tui --create-config' to generate a default config.")
}