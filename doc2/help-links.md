# Online help link registry

F1 and Help buttons open the Documentation Center. Keep this table synchronized with `internal/tui/help_links.go` and `docs/dc/generate-docs.js`; do not add another in-program F1 help document.

| Program location | Topic key | Documentation URL | Generator page |
|---|---|---|---|
| BLAST → Parameters | `blast-parameters` | `https://kirikirby.github.io/phytozome-go/dc/blast-parameters.html` | BLAST Parameters |
| BLAST → External references → InterPro | `external-references` | `https://kirikirby.github.io/phytozome-go/dc/blast-analysis-controls.html` | External References, Family BLAST, and Filtering |
| BLAST → External references → PHgo Motif Checker | `motif-checker` | `https://kirikirby.github.io/phytozome-go/dc/motif-checker.html` | PHgo Motif Checker |
| BLAST → Family BLAST | `family-blast` | `https://kirikirby.github.io/phytozome-go/dc/family-merger.html` | Family Merger |
| BLAST results → Filter | `blast-filter` | `https://kirikirby.github.io/phytozome-go/dc/blast-analysis-controls.html` | External References, Family BLAST, and Filtering |
| Any result/Canvas table → header → View | `column-reference` | `https://kirikirby.github.io/phytozome-go/dc/column-reference.html#column-{id}` | Column Reference |
| Documentation Center → Workflow Reference → External Automation API | `external-automation` | `https://kirikirby.github.io/phytozome-go/dc/external-automation.html` | External Automation API |

Column View uses the selected column ID as an anchor on the unified English Column Reference page. Column descriptions are not duplicated in an in-program help popup, and the fixed-width table wraps long identifiers inside their cells.
