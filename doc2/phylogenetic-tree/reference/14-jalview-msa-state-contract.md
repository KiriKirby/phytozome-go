# Jalview MSA State Contract

This note defines the PHgo contract for JalviewJS state saved by **File > Save**.
Save is manual and durable: it preserves alignment edits, row states, features,
groups, annotations, markers, render settings, and colours for the next Canvas
snapshot or page reopen. It must not persist transient UI state such as open
menus, popup coordinates, scroll offsets, window geometry, cursors, or browser
viewport dimensions.

## Identity, order and reset

Default order is Canvas item order, then ascending original row number. Review
table sorting and MEGA FASTA output order do not change it. Runtime FASTA joins
metadata by taxon id; missing, duplicate and unknown taxa fail explicitly.
Jalview copies preserve taxon id through the dataset sequence. Feature,
annotation and group references carry that id, including duplicate-name rows.

Every successful tree refresh discards all saved and unsaved MSA state. File >
Reset MSA, immediately before Save/Apply, resets MSA without recomputing a tree.
The server records `defaults_reset` to stop snapshot/Wizard cache resurrection.
Save and Apply include `payload_updated_at`; stale pages receive HTTP 409.
Explicit empty arrays/maps survive JSON snapshot round trips as intentional
clears. Null/absent fields remain legacy partial-update placeholders.

Ctrl+S saves; Ctrl+R applies. With exactly one sequence selected, Space toggles
its PHgo checkbox and F2 opens the browser rename prompt. Feature Settings
right-click offers Rename feature and Delete feature. Rename preserves the
feature style; deletion is durable after Save. Print, Hide Insertions and Hide
Sequences are removed from the exposed menus.

## Colour State

PHgo stores the active global colour scheme in `msa_state.colours.scheme`.
`msa_state.settings.colour_scheme` may mirror the same value for diagnostics,
but restore must treat `colours.scheme` as authoritative.

The schema is:

```json
{
  "type": "builtin | user_defined | none",
  "name": "Jalview scheme name",
  "display_name": "human menu label",
  "applet_parameter": "A=ff0000;C=00ff00"
}
```

Built-in schemes use Jalview's own scheme names, for example `Clustal`,
`Blosum62`, `% Identity`, `Zappo`, `Taylor`, `Hydrophobic`,
`Helix Propensity`, `Strand Propensity`, `Turn Propensity`, `Buried Index`,
`Nucleotide`, `Purine/Pyrimidine`, `RNA Helices`, `T-Coffee Scores`, and
`Sequence ID`.

On restore, PHgo verifies the built-in scheme through
`jalview.schemes.ColourSchemes` and then calls
`AlignFrame.changeColour_actionPerformed(name)`. That uses Jalview's native
path for rebuilding the scheme object, repainting, and synchronizing the Colour
menu. PHgo must not infer a built-in scheme from the checked menu item alone,
because the `User Defined...` menu entry is an action, not a durable scheme.

User-defined schemes are serialized with Jalview's
`UserColourScheme.toAppletParameter()`. Restore constructs a
`UserColourScheme` from that parameter and applies the object directly through
`AlignFrame.changeColour(...)`; the saved display/name is reapplied only as
metadata. A user-defined restore without `applet_parameter` is considered
incomplete and must be skipped rather than replacing residues with black.

Legacy snapshots that only contain `colour_scheme_name` remain readable. They
are normalized into the schema above during restore, but every new save writes
the structured `scheme` object.

## Popup Menus

Feature colours are stored as `colours.feature_styles`, each containing type,
Jalview's full colour descriptor (including gradients), and visibility. Render
order follows that list; transparency and group visibility are also saved.
Restore discovers types first, then applies styles, preventing Jalview's initial
discovery from overwriting restored colours.

Colour Text without Boxes darkens palette colours in linear sRGB to provide
at least 4.5:1 contrast against white, while displayed gaps are black. This
conversion is derived at paint/export time; saved schemes and background-box
colours remain intact. The same rule applies to sequence groups and export.
Reference: [WCAG 2.2 contrast minimum](https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html).

Only the root desktop canvas and menu are hidden through exact DOM parent
paths. Child-window canvases, feature-table controls and colour choosers remain
visible. Native opening actions show one loading shield and coalesce repeated
requests until the window is ready.

PHgo uses Jalview's sequence/group context menu for MSA editing only. The
Jalview RNA/VARNA 2D structure submenu is not part of the PHgo MSA workflow and
must not be added to the right-click popup. Removing the menu is a source-level
JalviewJS vendor patch, not a CSS hiding rule, so it cannot affect popup
positioning or leave invisible interactive items.

## Regression Requirements

- Selecting a built-in scheme such as Clustalx, saving, and refreshing must
  restore the same built-in scheme and must not check `User Defined...`.
- Selecting or creating a user-defined scheme, saving, and refreshing must
  restore the residue colour map from `applet_parameter`.
- Restore must never call generic `setGlobalColourScheme$O`, restore saved
  background colours, or apply null/unknown schemes except for explicit `None`.
- Right-click popups must not contain `VARNA 2D Structure`.
