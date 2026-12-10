# MSA exporter application integration

The PHgo MSA image exporter is a browser component owned by the
[tree-viewer repository](https://github.com/KiriKirby/phytozome-go-tree-viewer).
Its settings, rendering, advanced layout syntax, save-state rules, and UI tests
are documented in the component's
[MSA exporter design index](https://github.com/KiriKirby/phytozome-go-tree-viewer/blob/main/docs/msaexpor/README.md).

The main application owns the Go session service, Canvas state, snapshot
orchestration, and pinned-asset integration. The Jalview runtime and PHgo bridge
are maintained in the separate
[JalviewJS component](https://github.com/KiriKirby/phytozome-go-jalviewjs).
Pinned tags, checksums, staging scripts, and application entry points are listed
in the [component registry](../../components/README.md).

The exporter consumes the active MSA session through the PHgo bridge. It does
not modify alignments or trigger tree recomputation; export actions render the
current alignment to SVG, PNG, or PDF. Application service and snapshot
boundaries remain in [tree integration docs](../README.md).
