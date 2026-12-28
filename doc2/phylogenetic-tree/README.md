# Phylogenetic Tree System Design Index

This directory is the source of truth for the standalone phylogenetic tree system.

The tree system is intentionally independent from keyword search, BLAST review, normal Canvas FASTA export, and session export. Canvas is the launch surface and sequence selection surface, but tree analysis, tree preview, and tree export are owned by this subsystem.

## Core Decisions

- Canvas exposes a toggleable phylogenetic tree tool panel.
- `mega-phgo-runtime`, built from MEGA 12.1, remains the only alignment backend and the default tree-inference backend.
- IQ-TREE 3 is an optional official-release tree-inference backend; it consumes the MEGA-generated alignment and never replaces alignment.
- Runtime installation is folder-based: PHgo only uses the application-local `mega-phgo-runtime` folder and never searches `PATH` or installed MEGA folders.
- Reactree.js is the selected tree viewer and renderer core.
- The browser hosts the Reactree page, which provides the interactive tree UI, preview controls, and export controls.
- Rendering and graphical export belong to the external tree viewer service, not to the Go TUI.
- The initial tree preview is empty after the tool panel opens; computation starts only when the user explicitly refreshes the tree.
- Generated tree state must be preserved as artifacts so reopening a session can restore the same review state without recomputing.

## Document Map

- [Component reference indexes](./reference/README.md)
  Links to MEGA source audits, tree-viewer design contracts, and the
  application-owned runtime/MSA integration docs.
- [Architecture](./architecture.md)
  Defines process boundaries, ownership, lifecycle, and non-goals.
- [Canvas Tool Panel](./canvas-tool-panel.md)
  Defines the TUI panel, focus model, shortcuts, button behavior, yellow highlight style, and display-name workflow.
- [PHgo Runtime Pipeline](./phgo-runtime-pipeline.md)
  Defines the alignment and tree-computation pipeline and cache/recompute rules.
- [IQ-TREE 3 Integration](./iqtree3-integration.md)
  Defines release management, complete option routing, two-stage execution, and runtime audit behavior.
- [Reactree Viewer Integration](./reactree-viewer.md)
  Defines the app's local viewer service, Canvas session lifecycle, and pinned
  component asset handoff.
- [MSA Image Export Rewrite](./msaexport-image-export.md)
  Defines the `msaexpor` module that completely replaces the current PHgo MSA image-export workflow with a PHgo-owned export window inside the JalviewJS MSA page.
- [MSA Export Application Integration](./msaexpor/README.md)
  Links to the component-owned exporter design and records the app-side MSA
  session/snapshot boundary.
- [Artifact Contract](./artifact-contract.md)
  Defines the files and JSON contracts exchanged between Canvas, `mega-phgo-runtime`, and the viewer.
- [Implementation Plan](./implementation-plan.md)
  Defines the staged implementation path and test responsibilities.

## Boundary Statement

The Go TUI owns user workflow state, selected rows, runtime execution, and file contracts.

The tree viewer service owns tree rendering, tree interaction, graphical export, and browser-facing preview state.

The two systems communicate by stable artifacts and a small local service API.
