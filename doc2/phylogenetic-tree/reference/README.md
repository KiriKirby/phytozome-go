# Component reference indexes

MEGA 12.1 source maps, runtime internals, alignment/tree parameter audits, and
source-backed regression history now live with the owning
[MEGA PHgo runtime component](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime/tree/main/docs/phylogenetic-tree-reference/README.md).

The [tree-viewer component](https://github.com/KiriKirby/phytozome-go-tree-viewer/tree/main/docs)
owns Reactree and MSA exporter UI, rendering, and browser tests. The
[JalviewJS component](https://github.com/KiriKirby/phytozome-go-jalviewjs)
owns its runtime bundle and PHgo bridge.

This main repository keeps only application integration contracts:

- [PHgo runtime pipeline](../phgo-runtime-pipeline.md): Canvas request, runtime
  execution, artifact handling, and platform support.
- [Tree-system design index](../README.md): ownership, service lifecycle,
  snapshots, and links to each component's documentation.
- [Jalview MSA state contract](14-jalview-msa-state-contract.md): application
  snapshot and manual-save integration.
- [Component registry](../../components/README.md): pinned tags, release assets,
  checksums, and application entry points.
