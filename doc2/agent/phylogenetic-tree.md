# Tree and MSA agent index

Use this page for the application-level invariants. Component algorithms,
browser UI details, parameter audits, and build instructions live with their
owning repositories.

## Application rules

- MEGA PHgo runtime is authoritative for alignment and is the default tree
  inference backend. IQ-TREE 3 may be selected for tree inference only and must
  consume the MEGA-generated stable-ID alignment. Do not implement biological
  fallback algorithms or silently repair sequence data in Go.
- Only the bundled Windows amd64 or Linux amd64 MEGA runtime pair is valid. Never
  search `PATH` or installed MEGA directories. macOS system-tree stays
  unsupported until a native component release exists.
- Keep Canvas row identity/order separate from visible names. Join alignment,
  metadata, features, and groups by stable taxon IDs, not duplicate display
  names. Tree/MSA runtime input and Canvas FASTA export must share the current
  visible Canvas row order (including the active table sort); never silently
  restore historical source row numbers before alignment.
- Compute fingerprints cover selected rows, sequence content, target mode, and
  alignment/tree parameters. Label or viewer-only changes update previews
  without rerunning MEGA, except the first explicit refresh after opening a
  Canvas snapshot.
- Preserve durable Canvas tree artifacts and MSA state in snapshots. Tree and
  MSA use one selected-row set; MSA Apply/save generations must reject stale
  payloads.
- Cancelled background work must finish before returning control. Do not queue a
  synchronous UI update from the same TUI input event that is waiting on it.
- Keep PHgo row labels raw in payloads. Coordinate prefixes are viewer display
  metadata; do not add synthetic taxon-ID suffixes to user-facing names.

## Application documentation

- [Tree system index](../phylogenetic-tree/README.md)
- [Runtime and artifact pipeline](../phylogenetic-tree/phgo-runtime-pipeline.md)
- [IQ-TREE 3 backend](../phylogenetic-tree/iqtree3-integration.md)
- [Reactree service integration](../phylogenetic-tree/reactree-viewer.md)
- [MSA exporter integration](../phylogenetic-tree/msaexpor/README.md)
- [Jalview MSA snapshot contract](../phylogenetic-tree/reference/14-jalview-msa-state-contract.md)
- [Component registry](../components/README.md)

## Component documentation

- [MEGA source and runtime audits](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime/tree/main/docs/phylogenetic-tree-reference)
- [Tree viewer and MSA exporter contracts](https://github.com/KiriKirby/phytozome-go-tree-viewer/tree/main/docs)
- [JalviewJS source and PHgo bridge](https://github.com/KiriKirby/phytozome-go-jalviewjs)

Run the main repository checks with `go test ./...`, `go vet ./...`, and
`go build ./...` after staging pinned viewer assets. Component UI tests and
runtime builds belong in their owning repositories.
