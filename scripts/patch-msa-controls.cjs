// Keep the loose Jalview classes and the readable runtime bundles in sync.
const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '../internal/phylo/viewer_assets/assets/jalviewjs/swingjs/j2s');
const files = [
  'jalview/jbgui/GAlignFrame.js', 'jalview/gui/PopupMenu.js',
  'jalview/gui/FeatureSettings.js', 'jalview/gui/SequenceRenderer.js', 'jalview/datamodel/Sequence.js',
  'jalview/gui/AlignFrame.js', 'jalview/gui/JalviewColourChooser.js',
  'swingjs/plaf/JSTableUI.js',
  'core/corejvexamplefile.js', 'core/corejalview.js', 'core/core_jalview.js'
];
for (const file of files) {
  const filename = path.join(root, file);
  const original = fs.readFileSync(filename, 'utf8');
  let text = original.replace(/\r\n/g, '\n');
  // SwingJS can skip painting a zero-height table. Remove obsolete row DOM
  // when its model changes, before that early return leaves ghost labels and
  // checkboxes. This also covers deleting rows from other native MSA tables.
  const tableModelChange = 'case "model":\nthis.currentRowMin=this.currentRowMax=-1;';
  if (text.includes(tableModelChange) && !text.includes('phgoClearTableModelRows')) {
    text = text.replace(tableModelChange, () => tableModelChange + '\n// phgoClearTableModelRows\nif (this.domNode) this.domNode.replaceChildren();\nthis.havePainted=false;');
  }
  const copyIdentity = 'this.initSeqAndName$S$CA$I$I(seq.getName$(), oseq, seq.getStart$(), seq.getEnd$());';
  if (text.includes(copyIdentity) && !text.includes('this.phgoTaxonID=seq.phgoTaxonID')) {
    text = text.replace(copyIdentity, () => copyIdentity + '\nthis.name=seq.getName$();\nthis.phgoTaxonID=seq.phgoTaxonID || (seq.getDatasetSequence$() || {}).phgoTaxonID || "";');
  }
  if (text.includes('this.datasetSequence=dsseq;') && !text.includes('dsseq.phgoTaxonID=this.phgoTaxonID')) {
    text = text.replace('this.datasetSequence=dsseq;', () => 'this.datasetSequence=dsseq;\ndsseq.phgoTaxonID=this.phgoTaxonID || "";');
  }
  text = text.replace(/(var phgoReset=.*?\.c)\$S/g, '$1$$$$S');
  const aliases = file.startsWith('core/') ? { new_: 'Clazz_new_' } : { new_: 'Clazz.new_' };
  // Deferred native actions paint the loading shield before synchronous class
  // loading starts, sharing one lock across menus and colour dialogs.
  const windowActions = new Set(['findMenuItem_actionPerformed$java_awt_event_ActionEvent', 'font_actionPerformed$java_awt_event_ActionEvent', 'featureSettings_actionPerformed$java_awt_event_ActionEvent', 'alignmentProperties$', 'overviewMenuItem_actionPerformed$java_awt_event_ActionEvent', 'removeRedundancyMenuItem_actionPerformed$java_awt_event_ActionEvent', 'pairwiseAlignmentMenuItem_actionPerformed$java_awt_event_ActionEvent', 'textColour_actionPerformed$', 'annotationColour_actionPerformed$', 'annotationColumn_actionPerformed$java_awt_event_ActionEvent', 'showColourChooser$java_awt_Component$S$java_awt_Color$jalview_gui_JalviewColourChooser_ColourChooserListener']);
  text = text.replace(/(Clazz(?:\.newMeth|_newMeth)\(C\$, '([^']+)', function \(([^)]*)\) \{\n)(?!var phgoNativeWindowAction)/g, (whole, head, name) => {
    if (!windowActions.has(name)) return whole;
    return head + 'var phgoNativeWindowAction=window.__PHGOJalviewBridgeAPI;\nif(phgoNativeWindowAction && !phgoNativeWindowAction.nativeWindowOpening) {\nvar owner=this, params=arguments;\nphgoNativeWindowAction.runWindowOperation("Loading...",function(){\nphgoNativeWindowAction.nativeWindowOpening=true;\ntry { return owner["' + name + '"].apply(owner,params); } finally { phgoNativeWindowAction.nativeWindowOpening=false; }\n}).catch(function(error){phgoNativeWindowAction.debug("window-open-failed",{message:String(error)});});\nreturn;\n}\n';
  });
  text = text.replace('fileMenu.add$javax_swing_JMenuItem(printMenuItem);', '// PHgo: printing is replaced by image export.');
  for (const [method, message] of [['saveMSAStateManual', 'Saving MSA...'], ['applyMSASelection', 'Applying MSA...']]) {
    text = text.replace('bridge.' + method + '().catch(', 'bridge.runWindowOperation("' + message + '",function(){return bridge.' + method + '();}).catch(');
  }
  const save = 'fileMenu.add$javax_swing_JMenuItem(phgoSave);';
  if (text.includes(save) && !text.includes('var phgoReset=')) {
    const reset = `var phgoReset=${aliases.new_}($I$(2).c$$S,["Reset MSA"]);
phgoReset.addActionListener$java_awt_event_ActionListener({
actionPerformed$: function(e) { this.actionPerformed$java_awt_event_ActionEvent(e); },
actionPerformed$java_awt_event_ActionEvent: function(e) { window.__PHGOJalviewBridgeAPI.resetMSAState(); }
});
fileMenu.add$javax_swing_JMenuItem(phgoReset);
${save}`;
    text = text.replace(save, () => reset);
  }
  text = text.replace('this.add$javax_swing_JMenuItem(this.hideInsertions);', '// PHgo: hide insertions is intentionally unavailable.');
  const hideEnd = '), ' + aliases.new_ + '(P$.PopupMenu$6.$init$, [this, null])));\nthis.add$javax_swing_JMenuItem(menuItem);';
  text = text.replace(hideEnd, () => '), ' + aliases.new_ + '(P$.PopupMenu$6.$init$, [this, null])));\n// PHgo: hide sequences is intentionally unavailable.');
  const featureStart = 'function (rowSelected, type, typeCol, pt) {\n';
  if (text.includes(featureStart) && !text.includes('phgoFeatureMenuAction')) {
    const action = `function (rowSelected, type, typeCol, pt) {
var phgoFeatureSettings=this;
var phgoFeatureMenuAction=function(label,remove) {
var item=${aliases.new_}($I$(33).c$$S,[label]);
item.addActionListener$java_awt_event_ActionListener({
actionPerformed$: function(e) { this.actionPerformed$java_awt_event_ActionEvent(e); },
actionPerformed$java_awt_event_ActionEvent: function(e) { window.__PHGOJalviewBridgeAPI.editFeatureType(phgoFeatureSettings,type,remove); }
});
return item;
};
`;
    text = text.replace(featureStart, () => action);
    text = text.replace('var featureColour=typeCol;', 'men.add$javax_swing_JMenuItem(phgoFeatureMenuAction("Rename feature...",false));\nmen.add$javax_swing_JMenuItem(phgoFeatureMenuAction("Delete feature",true));\nmen.addSeparator$();\nvar featureColour=typeCol;');
  }
  // Both viewport and sequence-group Colour Text paths use this native draw.
  text = text.replace('this.graphics.setColor$java_awt_Color(resBoxColour.darker$());\n}if (currentSequenceGroup.thresholdTextColour', 'this.graphics.setColor$java_awt_Color(currentSequenceGroup.getDisplayBoxes$() ? resBoxColour.darker$() : resBoxColour);\n}if (currentSequenceGroup.thresholdTextColour');
  const draw = '}}charOffset=((this.av.getCharWidth$() - this.fm.charWidth$C(s))/2|0);';
  if (text.includes(draw) && !text.includes('phgoReadableTextBridge')) {
    text = text.replace(draw, `}}
var phgoReadableTextBridge=window.__PHGOJalviewBridgeAPI;
var phgoColourText=currentSequenceGroup != null ? currentSequenceGroup.getColourText$() : this.av.getColourText$();
var phgoBoxes=currentSequenceGroup != null ? currentSequenceGroup.getDisplayBoxes$() : this.av.getShowBoxes$();
if (phgoColourText && !phgoBoxes && phgoReadableTextBridge) this.graphics.setColor$java_awt_Color(phgoReadableTextBridge.readableResidueColour(this.graphics.getColor$(),s,false));
charOffset=((this.av.getCharWidth$() - this.fm.charWidth$C(s))/2|0);`);
  }
  if (text.replace(/\r\n/g, '\n') !== original.replace(/\r\n/g, '\n')) fs.writeFileSync(filename, text);
}
