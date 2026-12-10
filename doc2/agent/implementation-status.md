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
- macOS system-tree computation remains unsupported until a matching native
  runtime is published.
- The Linux archive includes a `phytozome-go.desktop` entry, a shell launcher,
  WezTerm, and the Linux MEGA/MUSCLE runtime. The launcher starts `core.bin`
  inside the bundled terminal, including when launched with no arguments.
- A live Linux desktop smoke test still needs to be run on the Linux host. The
  current Windows environment has no SSH client authentication configured for
  that host, so archive and launcher checks are the available local evidence.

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
