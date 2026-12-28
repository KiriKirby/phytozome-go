# IQ-TREE 3 Integration

## Scope and provenance

PHgo integrates the official [IQ-TREE 3](https://github.com/iqtree/iqtree3)
command-line release as an optional tree-inference backend. IQ-TREE remains an
unmodified upstream GPL-2.0 program. PHgo downloads the matching official
release asset and controls it through its CLI; no IQ-TREE algorithm source is
copied into this repository.

The option catalog is audited against IQ-TREE 3.1.4
`utils/tools.cpp::parseArg` and `iqtree3 --help`. It covers general inference,
checkpointing, partitions, likelihood mapping, search, support, ModelFinder,
rates/mixtures, topology and symmetry tests, concordance factors, pathogen
analysis, dating, output, and expert controls. The final advanced page accepts
additional upstream arguments so new or source-only switches remain reachable
between PHgo catalog updates. PHgo rejects attempts to override the managed
input, output prefix, and thread boundary.

Run `scripts/audit-iqtree-options.ps1` with the audited source checkout and
binary to repeat the check. At commit
`6100a5f08984fc48224a1209f9702cc19f46303f`, the source parser exposes 784
case-sensitive tokens and PHgo maps 139 canonical inference options. The audit
requires every ordinary inference help row to map to a catalog or PHgo-managed
flag. It deliberately excludes the separate AliSim alignment simulator,
Gentrius species-tree enumeration, consensus/RF utility modes, random-tree
generation, aliases, and developer/debug switches. `iqtree.extra_args` remains
the lossless path for supported source-only inference flags.

## User workflow

The first system-tree tab begins with the inference-program selector:

- `MEGA 12.1 + PHgo runtime v20261210` is the default.
- `IQ-TREE 3 (official iqtree3 release)` selects IQ-TREE inference.

Selecting IQ-TREE immediately checks GitHub Releases. If no managed copy is
installed, PHgo asks before downloading. If a newer release exists, PHgo asks
before replacing the managed copy. Declining an update keeps the installed
version; declining the first download leaves IQ-TREE unavailable until the user
selects it again or refreshes and approves installation.

The release check runs inside a visible, cancellable progress page. The Canvas
page is intentionally stopped before the check, so the progress page is shown
before any network request instead of leaving an unexplained blank terminal
while GitHub responds.

The managed directory is `iqtree3/` beside the application. Installation is
staged, version-probed, and atomically swapped. PHgo selects the official asset
for Windows amd64, Linux amd64/arm64, or macOS amd64/arm64. A platform without
an official matching asset is reported as unsupported.

## Two-stage computation

IQ-TREE does not provide sequence alignment. With IQ-TREE selected PHgo runs:

1. the existing MEGA 12.1 PHgo runtime with the selected Protein/DNA and
   ClustalW/MUSCLE settings to produce stable-ID `aligned.fasta`;
2. IQ-TREE 3 over that alignment with the complete IQ-TREE option map.

The current bundled MEGA runtime writes `aligned.fasta` before its combined
runtime entry point attempts a MEGA tree. For the IQ-TREE handoff PHgo accepts
that fresh, exact runtime-owned alignment even if the unused downstream MEGA
tree step cannot calculate distances (for example, two aligned sequences have
no common comparable sites). The handoff deletes any prior alignment artifact
before launch, so a failed alignment cannot be mistaken for a fresh result.
Only IQ-TREE inference errors can reject the tree after a successful handoff;
PHgo no longer asks the user to remove valid rows merely to satisfy an unused
temporary MEGA Neighbor-Joining tree.

The temporary MEGA tree produced by the current combined runtime protocol is
ignored. The IQ-TREE `.treefile` is the rendered tree. This preserves existing
alignment semantics and avoids implementing biological alignment in Go.

The default IQ-TREE model setting is `MFP`, enabling ModelFinder followed by
maximum-likelihood tree inference, and PHgo explicitly sends seed `1` for
reproducibility. The model control is a drop-down containing ModelFinder modes
and common fixed protein/DNA models, including `JTT`. Choose `JTT` to fix the
model directly. For a composable expression such as `JTT+F+G4`, choose
`CUSTOM`; the adjacent custom-expression field then appears. Parameters with a
finite upstream value set use drop-downs or checkboxes, while numbers, paths,
taxon lists, and intrinsically composable expressions remain text fields. All
sidebar text fields accept Backspace/Delete and the standard Ctrl-D/Ctrl-W/
Ctrl-U editing keys. A starting-tree value is checked before launch and must be
`PARS`, `RAND`, or `FILE`; choosing `FILE` reveals the path field, which must
name an existing tree file. This prevents an invalid path from
reaching an upstream Windows crash path. IQ-TREE's phylogenetic inference algorithm is maximum
likelihood; the tree-method selector and the first core setting state this
explicitly. `Model / ModelFinder mode` controls the substitution model or
automatic model-selection workflow, rather than selecting a different tree
algorithm. Other
displayed values mirror upstream defaults and are omitted when unchanged so an
unrelated control such as dating cannot accidentally activate a mode. The
default thread setting is `AUTO`, bounded by the machine's logical CPU count
through `--threads-max`. IQ-TREE benchmarks the actual data
and chooses the efficient worker count. A real Windows v3.1.4 probe on an
eight-logical-CPU host selected two threads for the supplied example alignment,
confirming that a fixed maximum worker count would have been slower.

## Artifacts and audit

The run directory preserves the MEGA alignment sub-run plus IQ-TREE output,
including `.treefile`, `.iqtree`, `.log`, stdout, stderr, request, response,
aligned FASTA, final Newick, and the PHgo manifest. The viewer payload carries
grouped `analysis_details` with:

- exact program/version and command;
- normalized PHgo settings and every option value;
- input counts and all fingerprints;
- complete runtime request and response;
- MEGA alignment request/response;
- IQ-TREE selected model, full `.iqtree` report, and full log.

The browser File tab contains an Analysis `Details` command outside the File
group. It opens a right sidebar and `Copy all` copies every group. MEGA runs use
the same audit surface. IQ-TREE runs begin with a visual inference-decision
summary: an arrow flow from MEGA alignment through sequence-type handling,
ModelFinder or the fixed-model path, the selection criterion and final selected
model, maximum-likelihood search, and the final tree. Raw settings, commands,
reports, and logs remain in later audit groups instead of replacing this human-
readable explanation.
