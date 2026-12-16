# Method reference

## `system.describe`

Parameters: `{}`. Returns the installed schema version, transports, method
registry, FASTA header modes, every Family BLAST ranking column, and `surface`.
The surface inventory includes source capabilities, all enabled NCBI search
types and result domains, BLAST programs, fallback strategies, export formats,
external-reference switches, maintenance components, exclusions, and disabled
placeholders. Scripts should discover this response instead of hard-coding UI
menu positions.

## `species.list`

| Field | Type | Required | Meaning |
| --- | --- | --- | --- |
| `database` | string | yes | `phytozome`, `lemna`, `cyp`, `tair`, or `ncbi`. |
| `search` | string | no | Case/punctuation-insensitive filter over IDs and labels. |

Important result fields are `ProteomeID`, `JBrowseName`, `GenomeLabel`,
`CommonName`, `SearchAlias`, `ReleaseDate`, and `IsOfficial`. Go model records
currently retain Go JSON field names; API request fields use stable snake_case.
For NCBI the catalog is its enabled Entrez search types rather than organisms.

## `keyword.search`

```json
{
  "source":{"database":"phytozome","species":"soybean"},
  "terms":[{"term":"Glyma.01G000100","symbol_name":"ExampleA"}],
  "fallback":["wide","broad"]
}
```

Normal search always runs first. Fallback strategies run in listed order after
an empty result or recoverable failure. Each attempt records its term, strategy,
row count, and any error. Supplied `symbol_name` is authoritative.

Each term can additionally provide `gene_locus` and `aliases`. Search tries the
primary `term`, then the gene locus, then aliases; for each value it applies the
normal/wide/broad fallback order. This replaces interactive empty-result prompts.

## `keyword.run`

Runs keyword search and the same keyword exporters used by the interface.

```json
{
  "source":{"database":"phytozome","species":"Arabidopsis thaliana"},
  "terms":[{"term":"AT1G01010","symbol_name":"NAC001"}],
  "fallback":["wide","broad"],
  "export":{
    "directory":"C:/results/NAC",
    "base_name":"arabidopsis",
    "write_excel":true,
    "write_fasta":true,
    "write_raw_excel":true,
    "write_session":true,
    "fasta_header_mode":"phgo_lite"
  }
}
```

`selected_indexes` is a zero-based list into the search-order row array. Omit it
to select every row. Raw Excel plus FASTA also writes `BASE_raw.fasta`.

## `sequence.resolve`

```json
{
  "source":{"database":"phytozome","species":"Arabidopsis thaliana"},
  "input":">query\nMSTES..."
}
```

`input` accepts FASTA, supported Phytozome/TAIR report URLs, and identifiers
under source-specific resolver rules. The response contains `resolved` and the
shared `QuerySequenceSource` record. An unrecognized value returns
`resolved:false`; source or network failures are errors.

## `runtime.status` and `runtime.install`

`runtime.status` takes optional `components`; valid keys are `blastplus`, `cyp`,
and `symbolname`. It reports readiness, managed path, update availability, and a
diagnostic message. CYP status may contact its manifest; a valid local database
remains usable if the manifest is unavailable.

Installation is explicit:

```json
{"component":"blastplus"}
```

For `symbolname`, optional `path` chooses the destination PGD. Progress is sent
as `event` notifications. Concurrent BLAST jobs still share one automatic
BLAST+ bootstrap because BLAST cannot execute without that runtime.

## `session.inspect`

```json
{"path":"C:/results/run.pgo"}
```

Returns snapshot context, keyword/BLAST row counts, keyword source state,
configured BLAST settings, export settings, external references, artifact
count, and cache-entry count. It never emits bulk sequence or artifact payloads.
Snapshots containing canvas/MSA state are marked `excluded_surface:"canvas"`;
their canvas/tree/MSA content is not exposed for automation.

## `workflow.run`

Runs the batch described in [Declarative workflow schema](workflow-run.md). The
result contains per-job keyword attempts and per-target counts, paths, and errors.

Job `references` supports `auto_label_blast_hits`, `use_uniprot`,
`use_interpro`, and `compare_interpro_with_query`. `motifs` retains request
order. Queries support direct sequences or keyword fields `term`, `symbol_name`,
`gene_locus`, and `aliases`, plus a per-query `source` override.
