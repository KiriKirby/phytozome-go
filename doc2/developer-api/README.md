# phytozome GO developer API

The external API turns the same workflow engine used by the terminal interface
into a scriptable local service. Scripts can discover live species identifiers,
search and export keywords, resolve sequence inputs, inspect runtime components
and sessions, execute multi-query/multi-species BLAST jobs, enable motifs,
apply Family BLAST duplicate rules, and export PHgo-compatible XLSX and FASTA.

## Start here

1. [Protocol and transports](protocol.md)
2. [Method reference](methods.md)
3. [Declarative workflow schema](workflow-run.md)
4. [Species identifiers](species-identifiers.md)
5. [Python client](python.md)
6. [Errors, events, retry, and concurrency](operations.md)

The contract version is `phgo.external/v1`. Run `core.bin api describe` to
read the installed executable's method and enum inventory. This runtime response
is authoritative when documentation and an older executable differ.

Within v1, new optional fields and methods may be added. Existing field meanings,
method names, and enum values will not be silently repurposed. Scripts should
ignore unknown response fields and retain request/result JSON beside scientific
outputs for reproducibility.

The API is not a screen-driving layer. It calls the same source connectors,
caches, BLAST engine, motif matcher, family merger, exporters, and adaptive
resource scheduler as the interactive application.

Canvas, phylogenetic-tree, and MSA automation are intentionally outside v1 for
now. `system.describe.surface.excluded_surfaces` reports that boundary. Disabled
or placeholder UI entries are also listed and are never advertised as working
API methods.

