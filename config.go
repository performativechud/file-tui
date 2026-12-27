package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config holds all user-configurable settings.
type Config struct {
	Output  OutputConfig            `toml:"output"`
	Extract ExtractConfig           `toml:"extraction"`
	UI      UIConfig                `toml:"ui"`
	Tools   ToolsConfig             `toml:"tools"`
	Presets map[string]PresetConfig `toml:"presets"`
}

// OutputConfig controls output file naming and location.
type OutputConfig struct {
	Dir    string `toml:"dir"`    // custom output directory (empty = beside source)
	Naming string `toml:"naming"` // template: {name}, {ext}, {date}, {hash}
}

// ExtractConfig controls archive extraction limits.
type ExtractConfig struct {
	MaxMB      int64 `toml:"max_mb"`      // max extracted bytes in MiB (0 = default 2048)
	MaxEntries int   `toml:"max_entries"` // max archive entries (0 = default 200000)
}

// UIConfig controls UI behavior and appearance.
type UIConfig struct {
	Theme             string `toml:"theme"`               // auto|dark|light|catppuccin|nord|dracula
	ShowLockedDefault bool   `toml:"show_locked_default"` // start with locked targets visible
	CompactMode       bool   `toml:"compact_mode"`        // denser list for small terminals
}

// ToolsConfig controls tool preferences.
type ToolsConfig struct {
	Prefer []string `toml:"prefer"` // preferred engine order when multiple available
}

// PresetConfig defines a named conversion preset.
type PresetConfig struct {
	Targets    []string          `toml:"targets"`     // output extensions
	MagickArgs map[string]string `toml:"magick_args"` // per-target ImageMagick args
	FFmpegArgs map[string]string `toml:"ffmpeg_args"` // per-target ffmpeg args
}

// DefaultConfig returns the default configuration.
func DefaultConfig() *Config {
	return &Config{
		Output: OutputConfig{
			Dir:    "",
			Naming: "file-tui-{name}.{ext}",
		},
		Extract: ExtractConfig{
			MaxMB:      0, // use built-in default
			MaxEntries: 0,
		},
		UI: UIConfig{
			Theme:             "auto",
			ShowLockedDefault: false,
			CompactMode:       false,
		},
		Tools: ToolsConfig{
			Prefer: []string{},
		},
		Presets: map[string]PresetConfig{},
	}
}

// configPath returns the path to the config file.
// If explicit path is provided, use it. Otherwise check standard locations.
func configPath(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	// XDG_CONFIG_HOME or ~/.config
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		configHome = filepath.Join(home, ".config")
	}
	return filepath.Join(configHome, "file-tui", "config.toml"), nil
}

// LoadConfig loads configuration from file, falling back to defaults.
func LoadConfig(explicitPath string) (*Config, error) {
	cfg := DefaultConfig()

	path, err := configPath(explicitPath)
	if err != nil {
		return cfg, err
	}

	// Config file is optional — if it doesn't exist, return defaults.
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return cfg, nil
	}

	_, err = toml.DecodeFile(path, cfg)
	if err != nil {
		return cfg, err
	}
	return cfg, nil
}

// EnsureConfigDir creates the config directory if it doesn't exist.
func EnsureConfigDir() (string, error) {
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		configHome = filepath.Join(home, ".config")
	}
	dir := filepath.Join(configHome, "file-tui")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// WriteDefaultConfig writes a commented default config to the given path.
func WriteDefaultConfig(path string) error {
	const defaultConfig = `# file-tui configuration
# All values are optional; commented lines show defaults.

[output]
# Custom output directory (empty = beside source file).
# Supports ~ expansion: "~/converted" or "$HOME/converted"
# dir = ""

# Output filename template.
# Placeholders: {name} (source basename without extension), {ext} (target extension),
# {date} (YYYYMMDD), {time} (HHMMSS), {hash} (first 8 chars of SHA256 of name+ext+date+time).
# naming = "file-tui-{name}.{ext}"

[extraction]
# Maximum extracted size in MiB (0 = built-in default of 2048 MiB / 2 GiB).
# max_mb = 0
# Maximum number of archive entries (0 = built-in default of 200000).
# max_entries = 0

[ui]
# Theme: auto|dark|light|catppuccin|nord|dracula
# theme = "auto"
# Show locked (unavailable) targets by default.
# show_locked_default = false
# Compact mode: denser list for small terminals.
# compact_mode = false

[tools]
# Preferred engine order when multiple tools can produce the same output.
# Example: prefer = ["magick", "ffmpeg"] prefers ImageMagick over ffmpeg for images.
# prefer = []

# Named conversion presets. Use with: file-tui --preset <name> <file>
# [presets.web-optimize]
# targets = ["webp", "avif", "jpg"]
# [presets.web-optimize.magick_args]
# webp = "-quality 85"
# avif = "-quality 50"
# jpg = "-interlace Plane -quality 85"
#
# [presets.archive-backup]
# targets = ["tar.zst"]
# [presets.archive-backup.magick_args]  # not used for archives, but kept for structure
`

	return os.WriteFile(path, []byte(defaultConfig), 0o644)
}

// expandPath expands ~ and environment variables in a path.
func expandPath(p string) string {
	if p == "" {
		return ""
	}
	p = os.ExpandEnv(p)
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	return filepath.Clean(p)
}

// GetOutputDir returns the configured output directory (expanded), or empty for beside-source.
func (c *Config) GetOutputDir() string {
	return expandPath(c.Output.Dir)
}

// GetExtractMaxBytes returns the max extraction bytes (0 = use default).
func (c *Config) GetExtractMaxBytes() int64 {
	if c.Extract.MaxMB <= 0 {
		return 0 // signal to use default
	}
	return c.Extract.MaxMB << 20 // MiB to bytes
}

// GetExtractMaxEntries returns the max extraction entries (0 = use default).
func (c *Config) GetExtractMaxEntries() int {
	return c.Extract.MaxEntries
}

// ApplyToExtractBudget applies config limits to an extractBudget.
func (c *Config) ApplyToExtractBudget(b *extractBudget) {
	if mb := c.GetExtractMaxBytes(); mb > 0 {
		b.maxBytes = mb
	}
	if entries := c.GetExtractMaxEntries(); entries > 0 {
		b.maxEntries = entries
	}
}

// ResolveNamingTemplate resolves the output naming template.
func (c *Config) ResolveNamingTemplate(srcBase, ext, date, time, hash string) string {
	tmpl := c.Output.Naming
	if tmpl == "" {
		tmpl = "file-tui-{name}.{ext}"
	}
	tmpl = strings.ReplaceAll(tmpl, "{name}", srcBase)
	tmpl = strings.ReplaceAll(tmpl, "{ext}", ext)
	tmpl = strings.ReplaceAll(tmpl, "{date}", date)
	tmpl = strings.ReplaceAll(tmpl, "{time}", time)
	if hash == "" {
		h := sha256.Sum256([]byte(srcBase + ext + date + time))
		hash = fmt.Sprintf("%08x", h[:4]) // first 8 chars of SHA256
	}
	tmpl = strings.ReplaceAll(tmpl, "{hash}", hash)
	return tmpl
}
