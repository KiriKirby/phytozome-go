# Errors, events, retry, and concurrency

Events contain UTC time, severity, stage, optional job/target, progress counts,
message, and a `recoverable` hint. The final method result is authoritative.

A target error does not erase completed exports. `workflow.run` records each
target's error. With `continue_on_error: true`, later jobs still run. Repeating a
manifest can reuse cached downloads, prepared BLAST databases, and search data.
Even when every job fails, a continued batch returns the job and target errors
in its result; inspect `failed` and the individual `error` fields before retrying.

The batch layer submits all target work and delegates limits to PHgo's shared
resource scheduler. Remote origins have independent adaptive pools. Healthy
origins grow cautiously; latency, transport failures, HTTP 429/5xx, and
`Retry-After` reduce only the affected origin. Local BLAST divides CPU threads
across concurrent workers.

The first BLAST batch in a process installs the application-managed NCBI
BLAST+ tools when `makeblastdb` or `blastp` is missing. Concurrent target jobs
share that one installation.

Do not wrap one PHgo process in an unbounded process pool. One workflow request
already coordinates parallel targets, queries, caches, and remote limits.

For reproducibility retain request/result JSON, program version, resolved species
catalog records, exported XLSX/FASTA, and downstream filtering logs. Cache data
is replaceable acceleration, not scientific output.

