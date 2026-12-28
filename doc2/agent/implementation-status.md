# Repository status and maintenance boundaries

This page records cross-repository ownership and active limits. Component build
instructions and component-specific histories live in the repositories listed
in the [component registry](../components/README.md).

## Current ownership

- The main repository owns the Go application, source adapters, workflow
  orchestration, stable interchange formats, packaging, and integration tests.
- Customized MEGA runtime, tree viewer, JalviewJS bridge/runtime, WezTerm
  configuration, and PHgo `tview` are maintained in separate repositories.
- Symbol Name and CYP/P450 databases are maintained in their own repositories.
- The main build pins immutable component tags and verifies SHA-256 before
  staging release files. A fresh checkout stages browser assets before Go tests
  or builds that embed them.
- WezTerm itself and NCBI BLAST+ are unmodified upstream distributions; they
  are not PHgo forks.

## Platform boundary

- Windows amd64 and Linux amd64 releases include the PHgo MEGA runtime and
  runtime-owned MUSCLE binary.
- IQ-TREE 3 is an optional managed upstream release. Selection checks the
  latest GitHub release and supports official Windows amd64, Linux amd64/arm64,
  and macOS amd64/arm64 assets. Tree computation still requires a supported
  MEGA alignment runtime, so this does not remove the current macOS alignment
  boundary.
- macOS system-tree computation remains unsupported until a matching native
  runtime is published.
- The Linux archive includes a `phytozome-go.desktop` entry, a shell launcher,
  WezTerm, and the Linux MEGA/MUSCLE runtime. The launcher starts `core.bin`
  inside the bundled terminal, including when launched with no arguments.
- Linux desktop validation was run on the user's Debian/LXQt X11 host. The
  bundled MEGA runtime probe and MUSCLE 5.3 execute successfully, and the
  WezTerm AppImage starts with its built-in extraction mode when FUSE is absent.
  The host's VirtualBox SVGA3D adapter reports no usable WebGPU compute
  workgroups, so the default WebGPU window failed. Configuration release
  `v0.1.1` now selects GPU-backed OpenGL only for Linux SVGA3D; other adapters
  retain WebGPU. The rebuilt bundle's desktop-entry Exec chain was launched
  without overrides: WezTerm and the existing Linux `core.bin` stayed running
  for over 10 seconds, with no window-creation errors. The existing core binary
  was reused because application Go sources were unchanged; the launcher,
  WezTerm wrapper, and pinned configuration were refreshed from the new bundle.

## Cleanup boundary

- Tracked `.codex` probes, captured pages, and temporary source snippets were
  removed from the repository.
- `_mega_source/` is an ignored local checkout/cache, not an input to release
  packaging. The canonical source and build notes are in the
  [MEGA component repository](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime/tree/v20261210/MEGA12.1-source).
  Existing files stay on disk when removing the old main-repository source
  mirror from version control.
- `tmp/`, `output/`, `bin/`, and `.cache/` may contain generated or user data;
  do not recursively remove them as repository cleanup.
- `doc2/phylogenetic-tree/` contains application integration contracts and
  design references. Current component source paths should point to component
  repositories, not deleted source directories in this checkout.

## Validation entry points

Use the documented [build and release workflow](release-process.md). For a
normal local development build, run `scripts/build-codex.ps1`; for a full
cross-platform package check, use the same script with `-Publish` only when
publishing is intended.
