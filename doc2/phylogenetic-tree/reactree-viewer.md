# Reactree application integration

The customized Reactree viewer is maintained in the
[tree-viewer component repository](https://github.com/KiriKirby/phytozome-go-tree-viewer).
Component-owned rendering, interaction, export, snapshot, and UI test contracts
are indexed in its [documentation](https://github.com/KiriKirby/phytozome-go-tree-viewer/tree/main/docs).

The main application currently pins tree-viewer release `v0.4.3`. Its List and
Analysis sidebars resize from the left edge, expose selectable text and compact
close controls, keep exclusion markers stable across Reactree redraws, and
share the active clade color with list rows. Browser zoom gestures and keyboard
shortcuts are captured as tree-display percentage changes so the surrounding
page remains at 100%.

The main application owns the Go viewer service, Canvas session lifecycle, and
MEGA runtime handoff. It starts a local session at
`http://127.0.0.1:<port>/sessions/<session_id>`, sends tree/alignment payloads,
and streams updates through the session API. Viewer assets are downloaded from
the pinned component Release, checksum-verified, and staged before Go embeds or
packages them. The main application's pinned versions and integration points
are listed in the [component registry](../components/README.md).

Canvas sessions and standalone Newick viewer sessions remain isolated. The
viewer renders supplied artifacts and presentation state; biological
computation stays in the bundled PHgo MEGA runtime described by the [runtime
pipeline](phgo-runtime-pipeline.md).

Canvas tree sessions expose `POST /sessions/{id}/tree/apply` for the viewer's
sequence list. Apply requires the current payload timestamp and the complete
set of stable taxon IDs with exact one-based Canvas coordinates. Selection
changes update the shared Canvas/MSA selection and recompute the tree; name
only changes update viewer metadata while preserving the tree payload timestamp
and Reactree instance. Tree-list exclusions use the MSA yellow state. While
tree-list mode is active, hovering a tree leaf name navigates the side list to
that sequence and highlights its row. Ctrl/Command+wheel over the tree changes
tree zoom and keeps the native zoom slider synchronized; the page frame remains
at its current browser zoom.
