# Component registry

This page is the project map for source, documentation, build outputs, and release ownership. Every maintained component below has an owning repository and an integration entry point. Component tags are pinned by the main application where binary compatibility matters.

## Repositories

| Component | Source and ownership | Documentation | Build/release artifact | Main-project integration |
| --- | --- | --- | --- | --- |
| Main application | [phytozome-go](https://github.com/KiriKirby/phytozome-go) | [README](../../README.md), [agent index](../../AGENT.md), [user documentation](../../docs/dc.html), [developer API](../developer-api/README.md), [design and integration docs](../) | App bundles on the main repository's [Releases](https://github.com/KiriKirby/phytozome-go/releases) | Go TUI, external JSON/Python automation, orchestration, data adapters and packaging |
| Symbol Name database | [phytozome-go-symbolname-db](https://github.com/KiriKirby/phytozome-go-symbolname-db) | Component repository | [database releases](https://github.com/KiriKirby/phytozome-go-symbolname-db/releases) | Downloaded database; see `internal/symbolname` |
| CYP / P450 database | [cypgo](https://github.com/KiriKirby/cypgo) | Component repository | [database releases](https://github.com/KiriKirby/cypgo/releases) | Downloaded database; see `internal/cyp` |
| MEGA PHgo runtime | [phytozome-go-mega-phgo-runtime](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime) | [component README](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime#readme); [MEGA source/runtime audit library](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime/tree/main/docs/phylogenetic-tree-reference); [application integration contract](../phylogenetic-tree/phgo-runtime-pipeline.md) | [Release `v20261210`](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime/releases/tag/v20261210) provides Windows amd64 (reused binary) and Linux amd64 runtime + MUSCLE archives, with SHA-256. Main package scripts download and verify these pinned assets. | `internal/megaphgo`, `scripts/prepare-mega-phgo-runtime-release.ps1`, runtime package scripts |
| IQ-TREE 3 | Unmodified upstream [iqtree/iqtree3](https://github.com/iqtree/iqtree3) (GPL-2.0) | [PHgo integration contract](../phylogenetic-tree/iqtree3-integration.md), [upstream manual](https://iqtree.github.io/doc/) | Optional official latest Release asset selected for the running OS/architecture; PHgo asks before first download/update and records version, source URL, and SHA-256 | `internal/iqtree`, `internal/phylo/iqtree_options.go`, `internal/phylo/iqtree_runtime.go` |
| Tree viewer | [phytozome-go-tree-viewer](https://github.com/KiriKirby/phytozome-go-tree-viewer) | [component README](https://github.com/KiriKirby/phytozome-go-tree-viewer#readme); [viewer and MSA exporter documentation](https://github.com/KiriKirby/phytozome-go-tree-viewer/tree/main/docs); [application integration](../phylogenetic-tree/reactree-viewer.md) | [Release `v0.4.3`](https://github.com/KiriKirby/phytozome-go-tree-viewer/releases/tag/v0.4.3) stabilizes exclusion markers, adds resizable/selectable right panes and compact close controls, synchronizes list-row coloring with Reactree, and redirects browser zoom gestures to tree zoom | `internal/phylo/viewer.go`, `scripts/prepare-tree-viewer-release.ps1` |
| MSA/JalviewJS | [phytozome-go-jalviewjs](https://github.com/KiriKirby/phytozome-go-jalviewjs) | [component build and provenance notes](https://github.com/KiriKirby/phytozome-go-jalviewjs#readme); [application MSA integration](../phylogenetic-tree/msaexpor/README.md) | [Release `v0.1.1`](https://github.com/KiriKirby/phytozome-go-jalviewjs/releases/tag/v0.1.1) provides the PHgo bridge/runtime bundle and SHA-256; the main build verifies and stages it | `internal/phylo/viewer_assets/assets/jalviewjs`, `scripts/prepare-jalviewjs-release.ps1` |
| Terminal UI widgets | [phytozome-go-tview](https://github.com/KiriKirby/phytozome-go-tview), based on upstream `github.com/rivo/tview` | [PHgo patch notes](https://github.com/KiriKirby/phytozome-go-tview/blob/main/PHGO_PATCHES.md) | Go module tag [`v0.1.0`](https://github.com/KiriKirby/phytozome-go-tview/tree/v0.1.0); source tests travel with the module | Pinned `replace` in `go.mod` |
| WezTerm configuration | [phytozome-go-wezterm-config](https://github.com/KiriKirby/phytozome-go-wezterm-config) | [component documentation](https://github.com/KiriKirby/phytozome-go-wezterm-config#readme) | [Release `v0.1.1`](https://github.com/KiriKirby/phytozome-go-wezterm-config/releases/tag/v0.1.1) ships the SHA-pinned Lua template, including a Linux-only GPU-backed OpenGL fallback for VirtualBox SVGA3D. Other adapters keep WebGPU. The WezTerm executable is unmodified and remains sourced from official releases. | `scripts/prepare-wezterm-config-release.ps1`, `scripts/wezterm-common.ps1` |
| WezTerm executable | [Official WezTerm project](https://github.com/wezterm/wezterm) | Upstream documentation and license | Official Windows, Linux, and macOS releases are downloaded during application packaging and kept in the app bundle; PHgo does not maintain an executable fork | `scripts/prepare-*-wezterm.ps1`, `scripts/package-*-wezterm.ps1` |
| tcell performance fork | [kivattt/tcell-naively-faster](https://github.com/kivattt/tcell-naively-faster) | Upstream fork documentation | Third-party performance fork pinned in `go.mod`; phytozome GO does not carry a separate source patch | Replaces `github.com/gdamore/tcell/v2` in `go.mod` |
| NCBI BLAST+ | Official NCBI distribution; no PHgo source fork identified | [BLAST docs](../../docs/dc/blast-plus-components.html) | Downloaded/installed by the BLAST+ package manager | `internal/blastplus` |

## Dependency map

```text
phytozome-go
├── Symbol Name DB release ──> local database loader
├── CYP/P450 DB release ─────> local database loader
├── MEGA PHgo runtime release > tree alignment and inference
├── IQ-TREE 3 official release > optional tree inference after MEGA alignment
├── Tree viewer release ─────> browser tree rendering and exports
├── MSA/JalviewJS release ───> browser alignment editing and exports
├── tview source module ─────> terminal UI
├── WezTerm config release ──> customized terminal behavior
├── WezTerm upstream bundle ─> desktop terminal host
├── tcell upstream fork ──────> terminal rendering/events
└── NCBI BLAST+ distribution > local sequence search
```

The main repository owns orchestration and stable interchange formats. It should pin component release tags and checksums, stage release files before Go embedding or package assembly, and keep component-specific build instructions in the owning repository. Never silently fall back to a different component version.

## Migration status

The two database projects already have separate public repositories and releases. The customized MEGA 12.1 source is published in its own repository with the MEGA GPL notice and PHgo runtime build entry point. Its prebuilt Windows and Linux runtime assets are published separately and pinned by the main app. The customized `tview` source is an independently pinned Go module. Reactree, MSA PDF export, and the PHgo-patched JalviewJS runtime also have separate source repositories and pinned binary/static-asset releases.
