## Documentation and release standards

- The static FASTA Header Tools page at `docs/wt.html` is maintained under the contract in `doc2/fasta-header-tools/README.md`. Before changing that page, read this entry and the full FASTA Header Tools document library. Keep the page static and preserve its inherited FrontPage visual layout; modernization belongs only in the internal HTML semantics and browser-side behavior. Update that library whenever its UI contract, FASTA transformation rules, browser/export limits, or test coverage changes.
  - The `docs/wt.html` page header is a locked compatibility boundary: it must retain the same legacy table structure and visual geometry as `docs/index.html`. In particular, do not add a `<!doctype>` (the page must render as `document.compatMode === "BackCompat"`), and preserve the outer `760`-pixel table, `160`-pixel banner, nested `150`-pixel banner table, and `50`-pixel navigation row. Only the navigation selection may differ, with `TOOLS` rendered as the selected item.
  - Keep all tool behavior in `docs/wt.js`; do not change the shared header/body layout merely to implement or refactor tool behavior. Before publishing any `wt.html` change, run `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check-wt-header.ps1` and compare the two pages in a browser: compatibility mode, outer page width, banner height, and navigation height must match.
- `README.md` must function as a real operator guide, not a short feature list.
- The README should explain the product through step-by-step usage, realistic examples, and user-facing outcomes.
- Document both `phytozome` and `lemna` workflows in plain language, including:
  - what each step asks
  - why the step exists
  - what kind of input is expected
  - what files are generated at the end
- Prefer concrete examples such as rice or soybean gene IDs, Phytozome report URLs, copied `list` output blocks, and batch BLAST usage instead of abstract placeholders.
- Do not reuse user-provided identifiers, species combinations, pathway panels, or research-specific examples in public documentation. When writing README examples, use fresh public examples that did not come from the user's prior workflow.
- Keep screenshots and README images that are part of the published website in a stable repository location such as `docs/images/`.
- Whenever output paths, cache paths, batch behavior, or recovery commands change, update the README and this file in the same change.
- Treat repository-root `docs/` as the GitHub Pages website root only. Keep HTML, favicon/logo/image assets, sitemap/robots, `.nojekyll`, and FrontPage-style `_vti_*` website metadata there. Do not add project design notes, implementation plans, audit references, or other Markdown documentation under `docs/`; new documentation belongs under `doc2/`.
- Treat repository-root `doc2/` as the project documentation root. Keep design docs, implementation notes, audit/reference libraries, report specs, snapshot docs, and future Markdown documentation under `doc2/`, preserving topic subdirectories such as `doc2/phylogenetic-tree/`, `doc2/ncbi/`, and `doc2/reports/`.
- Do not delete, clean, sanitize, filter, or specially whitelist the `docs/` website subtree during build/release work; keep release publishes subject to the same clean-worktree requirement as the rest of the repository.
- `docs/nac.html` is the embedded website changelog page. Every release publish must sync GitHub release history into that page with the same flat paragraph format as the existing `test` sample: newest release first, every title/body line rendered with the same `<p>...</p>` style, and exactly one blank separator line between release entries.
- The website favicon should use the small product icon variant. Keep `docs/favicon.png` aligned with `docs/logo3small.png`, and keep the homepage pointing at that favicon.
- Keep GitHub Pages publishing compatible with the `docs/` website root: preserve `docs/.nojekyll`, and do not reintroduce broken git submodule/gitlink entries such as `.codex/tripal_blast` that can make Actions checkout fail before Pages builds even start.
- Release packaging rules:
  - use the fixed release build template instead of hand-running ad hoc build commands:
    - Codex must directly use `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-codex.ps1`
    - local artifact build/test: `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-codex.ps1`
    - GitHub release build after committing the intended changes: `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-codex.ps1 -Publish`
    - optional explicit version format: `-BuildVersion vYYYYMMDDTHHMMSSZ`
  - `scripts\build-codex.ps1` is the only normal Codex-facing build entrypoint: without `-Publish` it must run the Windows-only development build/test flow and write artifacts only under `bin\`; with `-Publish` it may forward to the full cross-platform release build
  - the new main interface is enabled in code, not by packaging environment variables or WezTerm config. Do not reintroduce `PHGO_NEW_MAIN_INTERFACE` or `PHGO_BUNDLE_NEW_MAIN_INTERFACE_DEFAULT` as packaging-time requirements.
  - local development builds/tests must stay Windows-only; do not reintroduce Linux/macOS dev helper build entrypoints
  - do not write casual development executables into the repository root; keep generated build/test artifacts under `bin\`
  - `scripts\build-release.ps1` owns clearing `bin/`, rebuilding all supported release artifacts, validating package contents, extracting/verifying Windows icons, and writing `bin\SHA256SUMS.txt`
  - Windows packaging must copy `core.bin` to a temporary `.exe` probe path and validate that `api describe` emits parseable `phgo.external/v1` JSON; this catches console/API packaging regressions before either development or release artifacts are accepted
  - release publishing must also update `docs/nac.html` from GitHub release notes before packaging/pushing, so the embedded website changelog stays in sync with released titles and bodies
  - release publishing must not exclude or special-case the website files under `docs/`; upload the whole website subtree together with normal repository changes
  - release-time WezTerm asset downloads must tolerate transient upstream CDN/GitHub failures such as HTTP `504`; keep retry/backoff logic in the packaging path instead of treating one timeout as a hard release failure
  - keep release assets aligned with the actual executable names documented in the README
  - all desktop release assets should use the bundled `WezTerm` runtime model instead of shipping bare `linux` or `darwin` binaries
  - macOS release artifacts should be normal app bundles packaged as archives containing `phytozome GO.app`, not raw `darwin` executables
  - `scripts/prepare-mega-phgo-runtime-release.ps1` downloads the immutable component release pinned in `internal/megaphgo/runtime-release.json`, checks SHA-256 and stages the archives under `assets/mega-phgo-runtime/<platform>/runtime/`. Each populated runtime directory must contain the PHgo executable and its paired MUSCLE binary (`muscleWin64.bin` or `muscleUnix64.exe`).
  - Runtime probes must execute only on their native operating system. Windows release preparation probes the Windows runtime and validates Linux/macOS runtime file pairs without trying to execute foreign binaries; native Linux runtime behavior is checked on Linux.
  - Windows release packaging copies the runtime files beside the app binary; Linux packaging includes them under `mega-phgo-runtime/` beside `core.bin`. Both runtime archives are downloaded from the separate component release during packaging and the app bundle runs without a runtime download step.
  - Linux amd64 bundles include the pinned Linux PHgo runtime and runtime-owned MUSCLE binary under `mega-phgo-runtime/`; macOS remains unsupported for system-tree until a matching native runtime is published.
  - Never use MUSCLE-only folders, MEGA-CC binaries, installed MEGA files, or renamed placeholders to satisfy runtime packaging validation.
  - IQ-TREE 3 is not repackaged into the PHgo release. When selected, the app
    checks the official `iqtree/iqtree3` GitHub Release, asks before first
    download or update, verifies the executable version after staged
    extraction, and records the asset URL and SHA-256 in `iqtree3/install.json`.
  - `scripts/prepare-tree-viewer-release.ps1` and `scripts/prepare-jalviewjs-release.ps1` download checksum-verified browser assets from their pinned component releases before app compilation. Component source builds and UI tests belong in those repositories.
  - During coordinated viewer development only, `scripts/build-codex.ps1 -UseLocalTreeViewerAssets` verifies and preserves the already-staged Reactree and JalviewJS browser bundles. This switch is rejected for `-Publish`; releases must still use the checksum-pinned component assets.
  - `scripts/prepare-wezterm-config-release.ps1` stages the pinned PHgo Lua template; `scripts/wezterm-common.ps1` injects the app version. WezTerm executable downloads remain from the official upstream release.
  - Windows WezTerm bundles must build one `.ico` stack from `docs/logo3small.png` and `docs/logo3large.png`: Windows shell small/list/details slots (`16`, `20`, `24`, `32`, `40`) must use `docs/logo3small.png`, while larger icon slots (`48`, `64`, `128`, `256`) use `docs/logo3large.png`; apply that `.ico` to both the launcher executable icon and the embedded WezTerm window executable icon as executable resources only
  - do not package source logo image files in release zips; specifically, `docs/logo.png`, `docs/logo2.png`, `docs/logo3large.png`, `docs/logo3small.png`, `logo.png`, `logo2.png`, `logo3large.png`, `logo3small.png`, and `phytozome-go-window-icon.png` must not appear in `phytozome-go_windows_amd64_wezterm.zip`
  - the README lead image must use `docs/logo3large.png`
  - prefer publishing GitHub releases with explicit release notes that summarize user-visible changes and supported platforms

## Testing and validation

- Unit tests:
  - `FetchSpeciesCandidates` using sample HTML of `download/` structure.
  - `DetectBlastCapabilities` with mocked release metadata.
  - `AvailableBlastPrograms` for capability matrix permutations.
- Integration tests:
  - Simulate BLAST form submission via recorded HTML if server parsing is fragile.
  - Local BLAST end-to-end run when `blast+` available in test environment.
- Before release:
  1. run `gofmt`
  2. run `go test ./...`
  3. run `go vet ./...`
  4. build release artifacts
  5. verify expected CLI behavior (species listing, BLAST choices, file exports)

## Documentation Center

- The public static Documentation Center is rooted at `docs/dc.html`. Its topic
  pages live under `docs/dc/` and retain the legacy layout in
  `docs/dc/dc_sample.html`.
- `docs/dc/CONTENT_MODEL.md` defines the navigation and writing contract.
  `docs/dc/generate-docs.js` is the maintainable source for generated overview
  and topic pages; run `node docs/dc/generate-docs.js` after changing its topic
  data, then verify internal links and `git diff --check`.
- The Documentation Center must explain controls from implemented code rather
  than merely name features. Keep the Canvas PHgo FASTA header grammar and MSA
  image-export defaults/advanced-layout DSL documented as dedicated user-facing
  reference material whenever their generators, parsers, or UI controls change.
- Treat Documentation Center coverage as a code-to-doc matrix: every main tab,
  enabled data source, accepted input form, review-table action, analysis switch,
  export format, cache boundary, recovery path, and Explore tool needs a usable
  user-facing explanation. Long literal identifiers inside legacy-width tables
  must use fixed column sizing plus explicit wrapping so they cannot widen the
  760-pixel page.
- Browser titles use `PHgo - <page name>`. Pages represented by the main
  navigation use that navigation label (`DOCS`, `CONTACT`, or `TOOLS`); every
  other content page uses its actual article or feature name; and the home page
  is always `PHgo - Phytozome~goo!`.
- Documentation must distinguish released behavior from planned behavior. In
  particular, system-tree computation is Windows/Linux-amd64-only, the Symbol Name
  database is installed from a prebuilt manifest/release-asset path, and no
  numeric public error-code registry exists.
