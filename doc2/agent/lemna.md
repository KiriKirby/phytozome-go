## Top-level goals for lemna.org mode

- Provide a first-class `lemna` mode with the same user workflows as `phytozome` where feasible:
  - species search and selection
  - keyword mode (GFF3 + AHRD downloads)
  - BLAST mode (server submission where robust, and local BLAST fallbacks)
  - peptide FASTA export and resolving sequences from release FASTA
- Keep all site-specific scraping, download parsing, and fragile logic isolated under `internal/lemna`.
- Prefer reliable data sources: treat the `download/` release directory as the authoritative source of available databases/releases; use the public homepage only for labeling and "official" marking.
- Expose capabilities to the CLI so the workflow can choose between server BLAST and local BLAST fallbacks transparently.

## Reliability requirements and isolation

- Keep Phytozome-specific scraping and parsing isolated in `internal/phytozome`.
- Keep lemna.org download/GFF3/FASTA parsing and BLAST form handling isolated in `internal/lemna`.
- Keep workflow code dependent on a shared `internal/source.DataSource` interface where practical so higher-level flows remain unchanged.
- Prefer stable endpoints (the download directory) over fragile homepage or JS-bundled form parsing.
- Any homepage or frontend-bundle scraping is fallback-only and must be isolated and explicit about fragility and caching.
- Row-level source database webpage URLs such as `gene_report_url` must be authentic. Never synthesize, infer, or template-build a source webpage URL from gene IDs, accessions, JBrowse names, coordinates, release directories, or known-looking route patterns. Save a row-level webpage URL only when that exact page URL was obtained during the workflow from a user-provided report/browser URL or an explicit source response field/link. If a mode/database path cannot obtain a real row page URL, leave the field empty. Download/API/source-file URLs may still be recorded in separate provenance fields such as `lemna_gff_url`; do not overload row-level webpage fields with release URLs or traceability fallbacks.
- Search engines must not contain hardcoded term redirects or curated mappings from particular user search terms to fixed genes, loci, labels, or fallback query strings. Search results must come from the selected source's actual identifier, label, keyword, API, or local-index lookup path for the user's submitted term, not from source-code dictionaries of special cases.
- Avoid changing user-visible workflows unless explicitly requested.
- TAIR keyword/detail behavior is strict by selected release. TAIR10, TAIR9, TAIR8, TAIR7, TAIR11, and Araport11 keyword/detail lookup must use only the selected release's configured local GFF/FASTA assets; after a local release index miss, do not fall back to live TAIR search or another TAIR version. TAIR12 uses exact ENA PRJEB100887 queries and must not fall back to TAIR bulk assets. No result means no result for that selected version.
- TAIR historical release keyword searches should reuse the release index through memory, disk cache, and singleflight. Batch keyword worker count is separately tunable with `PHGO_TAIR_RELEASE_KEYWORD_WORKERS` and defaults high because concurrent requests coalesce into one index build and then become local lookups. TAIR12 ENA keeps its own remote setting `PHGO_TAIR_ENA_KEYWORD_WORKERS`.
- TAIR BLAST for TAIR10 through TAIR7 is local BLAST+ only against the selected release's configured official protein or nucleotide FASTA. Do not invent server fallback. Prepared BLAST databases and FASTA header indexes must be cached and reused; BLAST execution threads are controlled by `PHGO_TAIR_BLAST_THREADS` when present.

## Design decisions for lemna.org mode

1. Authoritative source
   - The `download/` directory and release metadata are authoritative for available species/releases and downloadable assets (GFF3, AHRD, protein FASTA).
   - The public homepage is used only to mark "official clones" (the small set advertised). Do not remove releases that exist in the download directory simply because the homepage doesn't list them.

2. Species candidate listing
   - If the total candidate count is small (configurable threshold, default <= 16), present the full list directly to the user (no search required).
   - If the list is longer, present a searchable/filterable UI.
   - Mark candidates that are "official" (present in the official clone list) and optionally pin them to the top.

3. BLAST capabilities and mapping
   - Map Query Type + Database Type into BLAST program:
     - Query Nucleotide + DB Nucleotide => `blastn`
     - Query Nucleotide + DB Protein => `blastx`
     - Query Protein + DB Nucleotide => `tblastn`
     - Query Protein + DB Protein => `blastp`
   - Determine capability for each species/release:
     - `HasServerNucleotideDB` / `BlastNDBID` (server-side nucleotide DB exposed with DB id)
     - `HasServerProteinDB` / `ProteinDBID` (server-side protein DB id exposed)
     - `HasProteinFasta` / `ProteinFastaURL` (protein FASTA available in download assets)
     - `HasNucleotideFasta` / `NucleotideFastaURL` (genome/transcript/CDS FASTA available in download assets)
   - Use capability discovery to present only valid choices to users and offer fallbacks:
     - If server-side program is unavailable, suggest local BLAST using downloaded FASTA.
     - If local BLAST is requested, download the matching FASTA, run `makeblastdb` with the correct DB type, run `blastn`/`blastx`/`tblastn`/`blastp`, parse, and return unified results.

4. BLAST submission strategy
   - For every lemna BLAST program (`blastn`, `blastx`, `tblastn`, `blastp`), if both online server capability and local FASTA capability are available, choose online first. Local BLAST+ is the fallback path, not a program-specific first choice.
   - Prefer server submission when:
     - The server exposes the required DB id(s).
     - The server form can be parsed reliably and submission can be polled.
   - Use local BLAST fallback when:
     - Server DB is not exposed for the requested program (particularly protein DB may be absent).
     - Server form parsing/submission/result retrieval is fragile/unreliable.
   - Current implementation treats server BLAST as the first execution path whenever capability detection says it is available; if automated result retrieval cannot be guaranteed, it falls back to local BLAST when matching FASTA + BLAST+ are available.
   - Do not pre-download FASTA or build local BLAST databases while the online path is still viable; defer local work until fallback is actually needed so the common online-first path stays fast.
   - Always surface the capability and the chosen path to the user.

5. Graceful failure and caching
   - Cache release metadata and capability detection to avoid repeated fragile parsing.
   - On submission failure, present clear diagnostic and a choice to retry via local BLAST or switch species/program.

## API surface (internal/lemna)

Add the following logical APIs (signatures adjusted to existing code style and `model` types):

- FetchSpeciesCandidates(ctx) ([]model.SpeciesCandidate, error)
  - Already implemented; ensure it:
    - Uses download/ directory as authoritative.
    - Marks `IsOfficial` on candidates matching the official clone list.
    - Populates `ProteomeID` / `BlastNDBID` if detectable.

- DetectBlastCapabilities(ctx, species model.SpeciesCandidate) (BlastCapability, error)
  - BlastCapability {
      HasServerNucleotideDB bool
      BlastNDBID int
      HasServerProteinDB bool
      ProteinDBID int
      HasProteinFasta bool
      ProteinFastaURL string
      HasNucleotideFasta bool
      NucleotideFastaURL string
    }
  - Use cached `releasesByJBrowseName` where possible.
  - Parse the concrete BLAST selector pages only if necessary to find DB ids.

- AvailableBlastPrograms(species model.SpeciesCandidate) ([]string)
  - Returns allowed programs based on capability and valid Query/DB combos.

- SubmitBlast(ctx, req model.BlastRequest) (model.BlastJob, error)
  - If server submission is chosen:
    - Build form payload and POST to lemna endpoints.
    - Handle Drupal/Tripal hidden fields, tokens, and possible redirects.
    - Persist job id and return standardized `model.BlastJob`.
  - If chosen local submission:
    - Download FASTA (if needed), build BLAST DB with `makeblastdb`, run appropriate `blast+` command, parse and return results.

- WaitForBlastResults(ctx, jobID, pollInterval, timeout) (model.BlastResult, error)
  - For server jobs: poll the site endpoints until results are available or fail safely.
  - For local DB runs: return the parsed result when command completes.

- SearchKeywordRows(ctx, species, query) ([]model.KeywordResultRow, error)
  - Already present; ensure it supports resolving sequences using the downloaded protein FASTA.

Notes:
- Keep all fragile HTTP parsing and form submissions inside `internal/lemna`; expose stable capability and job APIs to the rest of the app.
- If server BLAST requires JS or heavy dynamic behavior and can't be parsed, mark capability as unavailable and prefer local BLAST.

## CLI UX and interactive flow (lemna mode)

1. Mode selection
   - User selects `lemna` at startup.

2. Species selection
   - Call `FetchSpeciesCandidates()`.
   - If candidates <= threshold (default 16): list candidates numbered with label, common name, release date, and tags: `[official] [has-protein-fasta] [server-blastn]`.
   - If larger: present search prompt (support fuzzy search via `FilterSpeciesCandidates`).

3. Display capability summary for chosen species
   - Show available BLAST programs (server / local) and recommended defaults.
   - Example:
     - Available: `blastn (server)`, `blastx (server)`, `blastp (local only; protein FASTA available)`

4. BLAST configuration prompts
   - Query Type (Nucleotide / Protein)  - prefilled based on input sequence if possible.
   - Database Type (Nucleotide / Protein)  - only allowed combos shown.
   - Program  - inferred or chosen from available programs.
   - Advanced options (optional): e-value, max hits, filter, matrix, word size.
   - If the selected program requires a capability not provided by the server, prompt:
     - "Server does not expose required DB. Run local BLAST using downloaded FASTA? (yes/no)"

5. Submission and results
   - If server submission chosen: try the concrete Tripal/Drupal BLAST form, but fall back to local BLAST unless job id and result retrieval are both reliable.
   - If local BLAST chosen or used as fallback: download FASTA, run `makeblastdb` + `blast+`, show progress.
   - Present results in the same UI and allow export.
