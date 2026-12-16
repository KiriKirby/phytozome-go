# Declarative `workflow.run` schema

## Top level

```json
{"schema_version":"phgo.external/v1","continue_on_error":true,"jobs":[]}
```

`continue_on_error` continues later jobs after a job failure. Target tasks inside
one job complete independently and report their own errors.

## Job fields

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | Required folder and log identity. |
| `query_source` | source selector | Required when a query has `term` but no `sequence`. |
| `queries` | query array | Keyword identifiers and/or direct protein sequences. |
| `targets` | source selector array | BLAST target databases/species. |
| `keyword` | object | Fallback order and deduplication. |
| `blast` | object | Program and standard BLAST request settings. |
| `motifs` | string array | Ordered PHgo motif expressions. |
| `family` | object | Duplicate merge and ranking settings. |
| `export` | object | Output directory, formats, and FASTA header mode. |

## Source selector

```json
{"database":"phytozome","species":"soybean","proteome_id":0,"output_name":"soybean"}
```

Use `species` or `proteome_id`. Text selection prefers exact matches and rejects
ambiguous partial matches. Frozen manifests should store the live `proteome_id`
and returned label. `output_name` changes only the exported base filename.

## Queries

```json
{"term":"Glyma.01G000100","symbol_name":"ExampleA"}
```

```json
{"term":"reference-1","symbol_name":"ExampleA","header":">reference-1","sequence":"MPEPTIDE"}
```

Keyword rows resolve to protein sequences through their connector. Duplicate
source rows are removed by stable source/sequence identifiers.

## BLAST options

| Field | Default | Meaning |
| --- | --- | --- |
| `program` | `BLASTP` | Protein program. |
| `e_value` | application default | Provider-compatible threshold. |
| `comparison_matrix` | `BLOSUM62` | Protein matrix. |
| `word_length` | `default` | Provider/local default. |
| `alignments_to_show` | `100` | Requested maximum alignments. |
| `allow_gaps` | `true` | Gapped alignment. |
| `filter_query` | `true` | Low-complexity filter. |
| `execution` | source default | `local`, `remote`, or empty. |

Phytozome and TAIR default to managed local BLAST. Lemna is capability driven.

## Motifs and Family BLAST

Motif order is significant because result cells contain one-based match indexes.
The grammar matches the application Motif Checker. Batch family defaults enable
`merge_all_queries`, duplicate target merge, and best-hit retention. Discover
ranking column numbers through `system.describe`.

## Export

```json
{"directory":"D:/research/run-1","fasta_header_mode":"phgo_lite","write_excel":true,"write_fasta":true,"prepend_queries":false}
```

Each job gets a subfolder and each target matching `.xlsx`/`.fasta` base names.
`phgo_lite` generates `>species|ID(symbol)` where a symbol is available.

