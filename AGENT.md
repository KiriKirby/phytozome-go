# phytozome GO agent index

Keep this file short. Put durable component behavior and workflow contracts in the linked references, then update this index when those documents move.

## Project essentials

- Product: `phytozome GO`; Go module: `github.com/KiriKirby/phytozome-go`.
- Keep site-specific scraping under its source package and keep independent UI/runtime components behind documented artifact or API boundaries.
- Preserve licenses and provenance when moving third-party source or binaries. Release assets must be reproducible, checksummed, and tied to an immutable component version.
- Main repository ownership, component locations, build inputs, and releases are indexed in [doc2/components/README.md](doc2/components/README.md).

## Topic indexes

- Tree computation, MEGA runtime, Reactree, MSA/Jalview and snapshot contracts: [doc2/agent/phylogenetic-tree.md](doc2/agent/phylogenetic-tree.md).
- CLI interaction and report presentation: [doc2/agent/cli-and-reports.md](doc2/agent/cli-and-reports.md).
- External JSON/Python automation contracts: [doc2/agent/external-automation.md](doc2/agent/external-automation.md).
- Lemna integration and service/API behavior: [doc2/agent/lemna.md](doc2/agent/lemna.md).
- Database ownership, data sources and integration: [doc2/agent/databases.md](doc2/agent/databases.md).
- Documentation, packaging and release process: [doc2/agent/release-process.md](doc2/agent/release-process.md).
- Program F1/Help topic to Documentation Center URL registry: [doc2/help-links.md](doc2/help-links.md).
- Current implementation notes, priorities and known risks: [doc2/agent/implementation-status.md](doc2/agent/implementation-status.md).

When changing a component contract, update that component's own documentation and the component registry. Keep temporary probes, credentials, generated output and downloaded caches out of version control.
