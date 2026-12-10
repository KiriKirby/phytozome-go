# Phylogenetic tree implementation map

The Canvas tree workflow is implemented. This page is now a navigation map for
maintaining its contracts rather than a list of completed build phases.

## Ownership

- Application orchestration, runtime installation/validation, session state,
  and the local viewer service live in this repository.
- Customized MEGA runtime source and binary builds live in
  [phytozome-go-mega-phgo-runtime](https://github.com/KiriKirby/phytozome-go-mega-phgo-runtime).
- Reactree and PHgo tree-viewer source live in
  [phytozome-go-tree-viewer](https://github.com/KiriKirby/phytozome-go-tree-viewer).
- JalviewJS and its PHgo bridge live in
  [phytozome-go-jalviewjs](https://github.com/KiriKirby/phytozome-go-jalviewjs).
- Pinned component versions, release assets, checksums, and staging scripts are
  indexed in the [component registry](../components/README.md).

## Application contracts

- [Runtime pipeline](phgo-runtime-pipeline.md): process invocation, files,
  capability and cancellation boundaries.
- [Reactree viewer service](reactree-viewer.md): payload ownership, local HTTP
  and SSE, label mapping, snapshots, and browser integration.
- [Tree reference library](reference/README.md): MEGA source evidence and
  parameter behavior. MEGA source references resolve to the independent runtime
  repository; they are not a checkout requirement for the main application.
- [MSA export design](msaexpor/README.md): PHgo application integration for
  MSA export. JalviewJS bridge implementation and build notes are owned by its
  component repository.

## Validation

Stage pinned viewer assets before embedding packages, then use the main
repository's [build workflow](../agent/release-process.md). Source
builds and browser UI tests belong in their owning component repositories.
