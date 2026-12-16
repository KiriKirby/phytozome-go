# External automation contract

## Ownership and boundary

The main repository owns the stable external automation contract. The transport
is implemented in `internal/externalapi`; non-interactive biological work is
implemented in `internal/workflow/automation.go`. The transport must not copy or
reimplement source parsing, BLAST execution, motif matching, family ranking, or
export rules. Those remain shared workflow behavior.

The current public contract version is `phgo.external/v1`. Additive fields and
methods are allowed within v1. Removing or changing a field's meaning requires
a new contract version and a documented migration path.

## Supported transports

- `core.bin api serve` reads one JSON-RPC-compatible request per line from
  stdin and writes responses plus `event` notifications to stdout.
- `core.bin api call --request FILE METHOD` is the isolated one-shot form.
- `sdk/python/phgo` is a dependency-free Python wrapper around the one-shot
  transport. It is a convenience SDK, not a separate implementation.

Stdout is machine JSON. Progress and diagnostics from one-shot calls belong on
stderr. Never add banners, prompts, or terminal control sequences to API stdout.
On Windows, the visible `phytozome-go.exe` is a graphical launcher; scripts
must call the bundled console executable `core.bin` to exchange stdin/stdout.
Python and other process APIs can execute that PE file directly. PowerShell
does not treat the `.bin` suffix as an executable command, so developer examples
should use the Python SDK instead of a bare `.\core.bin` PowerShell invocation.

## Method registry

`system.describe` is the discovery root and must enumerate every public method,
enum, and family-ranking column. Current stable methods are `system.describe`,
`species.list`, `keyword.search`, `keyword.run`, `sequence.resolve`,
`runtime.status`, `runtime.install`, `session.inspect`, and `workflow.run`.

New non-interactive capabilities should be added to this registry before adding
an ad hoc command or language-specific wrapper. A UI-only feature should expose
its serializable request/result contract here when it gains script support.

Canvas, phylogenetic tree, and MSA remain explicitly excluded. Session
inspection may report their presence but must not return their state or payload.
Placeholder/disabled family-pathway search, Universal Filter, legacy filter,
and PDF data reports must be described as unavailable rather than simulated.

## Workflow behavior

`workflow.run` accepts direct protein sequences or keyword-derived query rows,
then executes one or more target species in parallel. It uses the same source
adapters, live species catalog, phygoboost scheduling, BLAST implementation,
motif syntax, Family BLAST rules, XLSX schema, and FASTA header generators as
the interactive workflow.

Phytozome and TAIR BLAST requests default to managed local BLAST because their
workflow adapters are local-first. Lemna remains capability driven unless the
request explicitly chooses `execution: local` or `execution: remote`.

When `continue_on_error` is true, a completed batch returns per-job and
per-target errors even if every job failed. Callers should inspect `failed`,
each job's `error`, and target errors to decide what to retry. A transport-level
error is reserved for requests that could not produce a batch result.

Before a BLAST batch starts, the API checks for `makeblastdb` and `blastp`.
When they are missing, it installs the application-managed NCBI BLAST+ runtime
once per process using PHgo's shared network scheduler, then shares that install
across the concurrent targets.

The API default Family BLAST settings merge all queries and enable duplicate
Gene ID merging. The ranking default remains `39>,35>,36>,38>` to match the
application. Workflows that require smaller-is-better E-value ranking must set
the last rule to `38<` explicitly.

## Concurrency and recovery

Automation submits the complete target workload. Source calls and BLAST stages
acquire the same shared managed capacity and origin-specific adaptive pools as
the TUI. Completed target exports remain usable when another target fails; the
response records the error at target and job level. Callers decide whether to
retry or continue.

## Documentation and tests

Developer-facing documentation lives under `doc2/developer-api/` and is linked
from the public Documentation Center rather than duplicated there. Keep examples
generic and do not publish task-specific identifier lists or research panels.

Contract changes require Go tests, `go test ./...`, the prescribed Codex build,
updated developer reference/Python SDK, and an updated Documentation Center link
when the developer-doc root moves.

