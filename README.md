# file-tui

<p align="center">
  <img src="docs/screenshots/1.png" width="720" alt="file-tui empty state">
</p>

<p align="center">
  <strong>A minimalist terminal UI for converting files.</strong><br>
  Detects type by magic bytes. Offers only valid targets. Never overwrites.
</p>

<p align="center">
  <a href="https://github.com/performativechud/file-tui/releases"><img alt="version" src="https://img.shields.io/github/v/release/performativechud/file-tui"></a>
  <a href="https://github.com/performativechud/file-tui/actions"><img alt="ci" src="https://img.shields.io/github/actions/workflow/status/performativechud/file-tui/ci.yml"></a>
  <img alt="go" src="https://img.shields.io/badge/go-1.24-00ADD8">
  <img alt="license" src="https://img.shields.io/github/license/performativechud/file-tui">
</p>

---

## Features

- **Magic-byte detection** — identifies files by content, not extension.
- **Smart targets** — only logically valid conversions are offered.
- **No overwrites** — collisions become `-2`, `-3`, …
- **Calm TUI** — one panel, responsive layout, muted palette, six themes.
- **Direct conversion** — `file-tui photo.png webp` skips the picker and prints the path.
- **Filter and vim keys** — `/` narrows targets, `j/k`, `g/G`, `Home/End` navigate.
- **Path autocomplete** — directories and files, with `~` expansion.
- **Archive safety** — byte and entry caps on extraction.
- **Cancellation** — `Esc` / `Ctrl+C` kills the whole process tree.

## Screenshots

<p align="center">
  <img src="docs/screenshots/1.png" width="100%"><br>
  <img src="docs/screenshots/3.png" width="100%">
</p>

## Install

```bash
# One-liner (Linux/macOS)
curl -fsSL https://raw.githubusercontent.com/performativechud/file-tui/main/install.sh | bash

# Custom install directory
curl -fsSL https://raw.githubusercontent.com/performativechud/file-tui/main/install.sh | bash -s -- -d ~/.local/bin

# Go
go install github.com/performativechud/file-tui@latest

# Build from source
git clone https://github.com/performativechud/file-tui.git
cd file-tui && go build -o file-tui .
```

**Arch Linux (AUR):**
```bash
yay -S file-tui
# or
cd packaging/aur && makepkg -si
```

## Usage

```bash
file-tui                     # empty UI, paste a path
file-tui <file>              # open with file loaded
file-tui <file> <format>     # convert directly, print output path
file-tui <file> -t <format>  # same, explicit flag
file-tui -- <file>           # end-of-options marker
file-tui --version           # print version
```

Direct conversion is script-friendly: progress goes to stderr, the output path
goes to stdout. Common aliases work (`jpeg`, `tif`, `tgz`, `txz`, `md` …).

```bash
file-tui shot.png webp
# → /home/me/shot/file-tui-shot.webp
```

### Keys

| State | Keys |
|---|---|
| empty | paste path · `enter` load · `tab` complete · `f1` help · `ctrl+c` quit |
| ready | `↑↓`/`j/k` select · `g/G` first/last · `enter` convert · `/` filter · `tab` locked targets · `esc` new file · `q` quit |
| filter | type to narrow · `enter` convert · `esc` clear |
| running | `esc` / `ctrl+c` cancel |
| done | `o` open folder · `enter`/`esc` new file · `q` quit |
| error | `r` retry · `enter`/`esc` back · `q` quit |

### Output

Written beside the source as `file-tui-<name>.<ext>`. Multi-page PDF output is
`file-tui-<name>-1.png`, `-2.png`, …

## Configuration

Run `file-tui --create-config` to write a commented TOML config. Themes:
`auto`, `dark`, `light`, `catppuccin`, `nord`, `dracula`. Naming templates
support `{name}`, `{ext}`, `{date}`, `{time}`, and `{hash}`.

## Dependencies

Detected at runtime — the more you have, the more targets unlock:

ImageMagick · ffmpeg · poppler · pandoc · LibreOffice · calibre · tesseract · 7-Zip

## Archive extraction limits

ZIP, TAR, and compressed single-file archives (gz, bz2, xz, zst) are checked
during extraction: total bytes (default 2 GiB) and entry count (default 200k).
Override with `FILE_TUI_MAX_EXTRACT_MB` and `FILE_TUI_MAX_EXTRACT_ENTRIES`
(`FILE_CLI_*` still accepted for compatibility).

7z and RAR extraction is delegated to the external 7z/unar tool. After extraction
completes, the directory is verified against the same limits. This is a
**post-extraction** check — only convert 7z/RAR archives from trusted sources.

## Limitations

- 7z/RAR relies on external tools; post-extraction verification does not prevent
  resource consumption during extraction.
- Multiline paste selects the first existing path.
- Minimum terminal width: 20 columns.
- Requires Go 1.24 to build.
- Runtime dependencies must be installed separately.

## Windows

Supported via cross-compilation. Process cancellation uses `taskkill`. Some
optional conversion utilities must be installed separately.

## Platforms

- **Linux (amd64, arm64):** Compiled and runtime-tested.
- **macOS (amd64, arm64):** Compiled. Runtime not yet verified.
- **Windows (amd64):** Supported via cross-compilation.

## License

MIT
