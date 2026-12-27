# Skillberth desktop

Tauri 2 desktop shell for Skillberth. It starts the Go engine as a bundled sidecar (`skillsend ui --addr 127.0.0.1:0 --no-open --exit-on-stdin-close`), reads the loopback URL from its stdout, and loads that URL in the app window. All scanning, symlink, Git, and Upstream logic stays in the Go `core`.

The window opens at 1000 × 650 and resizes down to 900 × 560. At widths below 1180, select a Skill to open its detail panel and press Escape to close it.

## Prerequisites

- Go 1.26+
- Rust and Cargo (the `tauri` package uses the platform WebView; on macOS, Command Line Tools are enough)
- Node.js 20+
- macOS: WebKit; Linux: WebKitGTK and the usual Tauri system libraries; Windows: WebView2

## Run

```bash
npm install
npm run dev
```

`tauri.conf.json` runs `scripts/build-sidecar.mjs` before dev and build. The script determines the Rust target triple, cross-compiles the Go binary as `src-tauri/binaries/skillsend-<triple>` (with `.exe` on Windows), and Tauri bundles it automatically.

## App icon

Edit `app-icon.svg` and run `npm run icons` in `desktop/` to regenerate the Tauri icons, splash mark, browser favicon and sidebar mark, and README preview. The in-app SVGs omit the outer Dock margin.

## Package

```bash
npm run build                         # platform installers; macOS also attempts a DMG
npm run build -- --bundles app        # macOS .app only
npm run build -- --debug --bundles app
```

Output normally lands under `src-tauri/target/release/bundle/` (or the directory in `CARGO_TARGET_DIR`). A macOS DMG needs a working `hdiutil`; in a restricted container, build the `.app` directly and ad-hoc sign it for local use:

```bash
codesign --force --deep --sign - path/to/Skillberth.app
```

Developer ID signing and notarization are not configured yet. Attach only the verified Apple Silicon DMG to the [release draft](../README.md#发版).

## Structure

```text
src-tauri/src/main.rs     sidecar lifecycle + window navigation + startup error screen
src-tauri/tauri.conf.json window, bundle, sidecar, icons
src-tauri/capabilities/   Tauri capability for the main window
src/index.html            hidden splash/error page used before the Go UI loads
scripts/build-sidecar.mjs target-triple-aware Go build
```

The data and safety rules are the same as the TUI: see the root [`README.md`](../README.md), [`CONTEXT.md`](../CONTEXT.md), and [`docs/adr/0007-tauri-desktop-shell.md`](../docs/adr/0007-tauri-desktop-shell.md).
