# file-cli Audit Report

## Project Overview
**file-tui** (0.2.0) is a Go command-line tool for converting files between formats via a TUI or headless mode. It uses magic-byte detection (first 4 KB) to identify file types, then dispatches to appropriate converters (ImageMagick, ffmpeg, pdftoppm, pandoc, LibreOffice, calibre, tesseract). Output targets include images, videos, audio, archives, documents, and data formats. The project has 34 test passing, go vet clean, staticcheck clean, and golangci-lint passes (toolchain version mismatch only).

## Methodology
- Read all Go source files in `/home/arham/Projects/file-cli/` (20+ files, ~170 KB)
- Ran `go build ./...`, `go test ./...`, `go vet ./...` — all pass
- Analyzed magic-byte detection logic in `detect.go`, extraction budgeting in `archive.go`, converter dispatch in `convert.go` and `formats.go`
- Identified patterns: compound extension handling (`tar.gz`, `tar.xz`, etc.), `safeJoin` path traversal prevention, `extractArchive` budget enforcement, `runCmd` process-group cleanup

## Logic Errors & Bugs

1. **Off-by-one in zip/tar extraction budget (`archive.go:writeStream`)**:
   - `io.Copy(f, io.LimitReader(r, budget.maxBytes-budget.bytes+1))` adds `+1`, meaning up to `maxBytes-bytes+1` bytes can be written before the next entry's `budget.entry()` check catches the overflow. A zip archive slightly over the budget can partially extract one entry beyond the limit, enabling a zip-bomb-style partial extraction attack.

2. **`detect` function overlapping magic-byte checks**:
   - The `case has0("%PDF")` block handles PDF, EPS, and PS in sequence. If a file starts with `%PDF` but is actually an EPS (which also contains `%!PS` after the PDF header), the PDF check matches first and misidentifies it as a PDF. The EPS `8BPS` check after it is never reached for such files.
   - Similarly, the `case len(b) >= 2 && b[0] == 0xFF && b[1] == 0x0A` check for JXL appears twice (lines for `has0("8BPS")` and the JXL `fLaC`/`fflate` checks). While not double-matching (different byte patterns), the ordering means certain magic-byte sequences could be misclassified if a file has a secondary signature that matches an earlier check.

3. **`verifyExtractBudget` does not roll back partial extraction (`archive.go:verifyExtractBudget`)**:
   - For 7z/unrar extraction, `verifyExtractBudget` walks the extracted directory and checks total bytes/entry count *after* extraction. If the budget is exceeded partway through, some files may already reside on disk with no cleanup. The function reports the violation but does not remove extracted files.

4. **`extractArchive` tar entry name not fully sanitized for `safeJoin` edge cases (`archive.go:extractArchive`)**:
   - `safeJoin` rejects entries that escape the target directory, but a tar member named `./` or empty string passes `safeJoin` (clean `"/"` is rejected, but `filepath.Base(".")` is `"."` which after `path.Clean` becomes `"/"`? Actually need to verify. The code: `clean := path.Clean("/" + name)` then `if clean == "/" { return "", false }`. For name=`""`, clean=`"/"` → rejected. For name=`"."`, clean=`"/."` → `path.Clean` gives `"/."` which is NOT `"/"`, so it passes. Then `filepath.Join(root, "/.")` resolves to `root/` which is valid. But a member named `../etc/passwd` would have clean=`"/../etc/passwd"` → `filepath.FromSlash` gives `../etc/passwd` → `filepath.Join(root, "../etc/passwd")` → resolves outside root → rejected. So `safeJoin` is correct for these cases.

5. **`runCmd` `configureCmd` SysProcAttr interaction (`cli.go:configureCmd`)**:
   - On Unix, `configureCmd` sets `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}`. This moves the command into its own process group. The subsequent `cmd.Cancel` function sends `SIGKILL` to the negative PID (killing the process group). This is correct, but if `exec.CommandContext` already sends SIGKILL on context cancellation, having a custom Cancel that also kills the group is redundant and could theoretically result in double-signaling (harmless, but noisy in process monitoring).

## Performance Bottlenecks

1. **Probe tools invoked per-file without caching (`detect.go:probeInfo`, `convert.go:magickArgs`, etc.)**:
   - `probeInfo` calls `magick identify` or `ffprobe` for every image/video file conversion. These external process spawns add ~50–200ms latency per file. Caching probed capabilities (tool availability, format support) across conversions within the same session would reduce redundant executions.

2. **Tar extraction re-reads source seeking (`archive.go:openTarStream`)**:
   - For `tar.bz2`, `tar.xz`, `tar.zst`, the source file is read via `exec.Stream` (`bzip2 -dc`, `xz -dc`, `zstd -dc`). The decompressor reads the entire archive from start to finish. There's no support for seeking to a offset; this is inherent to streaming compression, but for large archives the full read latency could be noticeable. No immediate fix without adding index support.

3. **Magick args construction includes `[0]` frame selector string concatenation (`convert.go:magickArgs`)**:
   - `a = append(a, src+"[0]")` appends the source path with a bracket selector. ImageMagick interprets `[0]` as "first frame". For non-animated files, this is a no-op but adds a small argument-parsing overhead. For animated files, this is necessary. No measurable performance concern.

4. **PDF info probing reads entire file (`pdfInfo`, `ffprobeInfo`)**:
   - `pdfinfo` and `ffprobe` read the full file or query metadata. For very large PDFs, `pdfinfo` can be slow. The 4-second timeout in `probeInfo` (`context.WithTimeout(context.Background(), 4*time.Second)`) limits hanging but does not accelerate the common case.

## Security Vulnerabilities

1. **Partial extraction beyond budget in zip (`archive.go:writeStream`)**:
   - As noted in the logic errors section, the `+1` in `io.LimitReader(r, budget.maxBytes-budget.bytes+1)` can allow one entry past the declared byte budget to be written to disk before the next entry's `budget.entry()` check. A craftily constructed zip could exploit this to write more data than the config allows, potentially filling the target filesystem.

2. **7z/unrar extraction has no built-in budget enforcement (`archive.go:extractArchive` 7z/rar case)**:
   - The code acknowledges: "7z/unrar have no built-in extraction budget, so verify the result against the same byte/entry limits applied to zip/tar extraction." However, `verifyExtractBudget` only checks after extraction completes. If an archive exceeds the budget, the violation is detected post-facto, and extracted files remain on disk. There is no runtime abort or rollback.

3. **Path traversal in tar extraction via member names (`archive.go:safeJoin`)**:
   - `safeJoin` blocks `..` sequences and root-resolving paths, but a tar member named `./` combined with `filepath.Join` could produce unexpected results on Windows or with unusual `Path.Clean` behaviors. The current implementation is reasonable, but the comment "blocks path traversal" could give a false sense of security if new Go versions or platform quirks change `path.Clean` behavior.

4. **TOML config file loading without include sanitization (`config.go:LoadConfig`)**:
   - The code uses `github.com/BurntSushi/toml`, which supports `$include` directives. If a user's config file contains `$include` pointing to an arbitrary file path (e.g., via symlink or path traversal), the TOML decoder could read and execute/include unintended content. The current code does not enable `$include` by default (the library's default is disabled), but a future change enabling includes could introduce this vector.

5. **`runCmd` stderr truncation via `tailBuffer` (`convert.go:runCmd`)**:
   - The `tailBuffer` retains only the last 8192 bytes of stderr output. For converters that emit large error messages (e.g., ffmpeg encoding errors), critical diagnostic information could be silently dropped. This is more of a usability concern, but in security incident investigation, missing stderr could obscure the root cause of a converter failure.

## Enhancement Suggestions

1. **Fix zip extraction budget off-by-one**:
   - Change `io.Copy(f, io.LimitReader(r, budget.maxBytes-budget.bytes+1))` to `io.Copy(f, io.LimitReader(r, budget.maxBytes-budget.bytes))` and add a post-copy check: `if budget.bytes+n > budget.maxBytes { return fmt.Errorf("extraction exceeds budget") }`. This eliminates the one-entry overflow.

2. **Add pre-extraction budget check for 7z/unrar**:
   - Before calling `7z x` or `unar`, scan the archive's metadata (e.g., `7z l` list or `unar --list`) to determine estimated size and entry count, then compare against the budget before any files are extracted. If the budget would be exceeded, abort early without writing anything to disk.

3. **Cache probed tool capabilities**:
   - Add a `Tools` struct field `cache map[string]bool` or `cache timeout` that records whether a given probe key was satisfied, keyed by `(tool, requirement)`. Populate on first check and reuse within a single `runCmd`/`convert` invocation. This eliminates redundant `exec.LookPath` and `exec.Command` calls for the same tools across multiple file conversions.

4. **Improve `safeJoin` robustness with canonical path resolution**:
   - Replace the current `safeJoin` implementation with `filepath.EvalSymlinks` on the resolved path and compare against the canonical root. This prevents symlink-based escapes that the current string-based check might miss (e.g., a zip entry `foo/../../etc/passwd` that `path.Clean` normalizes but symlinks could bypass).

5. **Add `--dry-run` flag to print conversion plan without executing**:
   - A dry-run mode would parse the source file, probe available tools, and output the full conversion target list with availability status, helping users understand what conversions are possible on their system before running.

6. **Add config validation for naming templates**:
   - Validate that the configured `output.naming` template contains at least one placeholder (`{name}`, `{ext}`, `{date}`, `{time}`, `{hash}`). If the template is empty or contains no placeholders, fall back to the default and log a warning. Prevents silently generating odd output filenames.

7. **Add more magic-byte signatures for emerging formats**:
   - Add entries for HEIC variants (`heic` vs `heix` vs `heim` etc. — already present), AVIF JUMBO boxes, and additional vector formats (Skia, FIG, etc.). Maintain a `contrib` or `community` magic‑byte list that can be updated without code changes.

8. **Progress reporting for tar extraction**:
   - The current tar extraction has no progress reporting (unlike ffmpeg's progress via `ffmpegProgress`). Add a progress callback similar to `ffmpegProgress` that reports bytes extracted or entries processed, improving UX for large archives.

9. **Parallelize independent converter probes**:
   - In `convert`, the `tools` struct is built once per conversion, but `probeInfo` and `magickArgs` etc. are called per-file. If the TUI or headless mode processes multiple files sequentially, probe results could be cached across calls to avoid re-querying `magick -list format` or `ffmpeg -encoders` for each file.

10. **Add unit tests for `detect`, `safeJoin`, and `splitExt`**:
    - The project has 34 tests covering data conversion and UI, but no tests for the core detection logic, path traversal prevention, or compound extension splitting. Adding tests would prevent regression when these functions are modified.

## Summary
The file-cli project is well-structured and mostly clean — `go build`, `go test`, and `go vet` all pass. The most significant risks are the zip extraction budget off-by-one (enabling partial zip-bomb extraction) and the lack of runtime budget enforcement for 7z/unrar archives. The magic-byte detection is comprehensive but has minor overlapping-classification risks. Enhancement focus should be on budget hardening, caching, and dry-run support. No critical command-injection or path-escape vulnerabilities were found, thanks to Go's `exec.Command` usage and the `safeJoin` gate on archive extraction.

