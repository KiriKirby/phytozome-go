import fs from "node:fs";
import vm from "node:vm";
import assert from "node:assert/strict";

const source = fs.readFileSync(new URL("./phgo-bridge.js", import.meta.url), "utf8");
const context = {
  window: {},
  document: {},
  console,
  URL,
  setTimeout,
  clearTimeout,
  setInterval: () => 0,
  clearInterval: () => {}
};
context.window.setTimeout = setTimeout;
context.window.clearTimeout = clearTimeout;
context.window.setInterval = context.setInterval;
context.window.clearInterval = context.clearInterval;
vm.createContext(context);
vm.runInContext(source, context, { filename: "phgo-bridge.js" });

const styleFor = (viewportOptions, group = null) => {
  const colour = {
    getRed$: () => 255,
    getGreen$: () => 0,
    getBlue$: () => 0,
    darker$: () => ({ getRed$: () => 178, getGreen$: () => 0, getBlue$: () => 0 })
  };
  const shader = {
    getColourScheme$: () => ({}),
    findColour$C$I$jalview_datamodel_SequenceI: () => colour
  };
  const viewport = {
    getShowBoxes$: () => viewportOptions.boxes,
    getShowText$: () => viewportOptions.text,
    getColourText$: () => viewportOptions.colourText,
    getTextColour$: () => ({ getRed$: () => 17, getGreen$: () => 17, getBlue$: () => 17 }),
    getResidueShading$: () => shader
  };
  const alignment = {
    findAllGroups$jalview_datamodel_SequenceI: () => group ? [group] : []
  };
  const sequence = {
    getLength$: () => 1,
    getCharAt$I: () => "A"
  };
  return context.window.PHGOJalviewBridge.testHooks.residueFormatStyle(viewport, alignment, sequence, 0);
};

{
  const style = styleFor({ boxes: false, text: true, colourText: true });
  assert.equal(style.showBoxes, false);
  assert.equal(style.showText, true);
  assert.equal(style.textFill, "#b20000");
}

{
  const style = styleFor({ boxes: true, text: true, colourText: true });
  assert.equal(style.showBoxes, true);
  assert.equal(style.showText, true);
  assert.equal(style.textFill, "#b20000");
}

{
  const style = styleFor({ boxes: false, text: false, colourText: true });
  assert.equal(style.showBoxes, false);
  assert.equal(style.showText, false);
}

{
  const group = {
    getStartRes$: () => 0,
    getEndRes$: () => 0,
    getDisplayBoxes$: () => true,
    getDisplayText$: () => false,
    getColourText$: () => false,
    getTextColour$: () => ({ getRed$: () => 0, getGreen$: () => 0, getBlue$: () => 255 }),
    getGroupColourScheme$: () => ({ getColourScheme$: () => ({}) })
  };
  const style = styleFor({ boxes: false, text: true, colourText: true }, group);
  assert.equal(style.showBoxes, true);
  assert.equal(style.showText, false);
  assert.equal(style.textFill, "#0000ff");
}

console.log("phgo bridge format tests passed");

{
 const readable=context.window.PHGOJalviewBridge.testHooks.readableTextColour;
 const linear=v=>v<=0.04045?v/12.92:((v+0.055)/1.055)**2.4;
 // Sample the entire RGB cube, including pale, saturated and neutral colours.
 for(let r=0;r<=255;r+=17) for(let g=0;g<=255;g+=17) for(let b=0;b<=255;b+=17){
  const hex='#'+[r,g,b].map(v=>v.toString(16).padStart(2,'0')).join('');
  const converted=readable(hex);
  const rgb=[1,3,5].map(i=>linear(parseInt(converted.slice(i,i+2),16)/255));
  const contrast=1.05/(.2126*rgb[0]+.7152*rgb[1]+.0722*rgb[2]+.05);
  assert.ok(contrast>=7,`${hex} -> ${converted}: ${contrast}`);
 }
 for(const hex of ['#ffffff','#eeeeee','#888888','#111111','#000000','#101820']) assert.equal(readable(hex),'#000000');
 // Pastels used by built-in residue schemes must become vivid text, rather
 // than an equally desaturated dark grey. Preserve channel order (hue family).
 for(const hex of ['#ffafaf','#80a0f0','#c048c0','#80ff80','#80ffff','#f01505','#f09048','#ffff00']){
  const rgb=[1,3,5].map(i=>parseInt(hex.slice(i,i+2),16));
  const output=[1,3,5].map(i=>parseInt(readable(hex).slice(i,i+2),16));
  assert.ok((Math.max(...output)-Math.min(...output))/Math.max(...output)>=0.8,`${hex} must remain saturated`);
  for(let i=0;i<3;i++)for(let j=0;j<3;j++)if(rgb[i]>rgb[j])assert.ok(output[i]>=output[j]);
 }
}

{
  const find = context.window.PHGOJalviewBridge.testHooks.findSequenceBySavedReference;
  const sequence = (taxonID, name) => ({
    phgoTaxonID: taxonID,
    getName$: () => name
  });
  const sequences = [sequence("PHGOT000001", "first"), sequence("PHGOT000003", "third")];
  const frame = {
    viewport: {
      alignment: {
        getSequences$: () => sequences
      }
    }
  };
  assert.equal(find(frame, { taxon_id: "PHGOT000003", sequence_index: 1 }), sequences[1]);
  assert.equal(find(frame, { taxon_id: "PHGOT000002", sequence_index: 1 }), null);
  assert.equal(find(frame, { display_name: "third", sequence_index: 0 }), sequences[1]);
  assert.equal(find(frame, { sequence_index: 0 }), sequences[0]);
}

{
  const hook = context.window.PHGOJalviewBridge.testHooks.featureTextColour;
  assert.equal(hook(["#ff0000"], "#111111"), "#ffffff");
  assert.equal(hook(["#ffff00"], "#111111"), "#111111");
  assert.equal(hook([], "#123456"), "#123456");
}

{
  const layout = context.window.PHGOJalviewBridge.testHooks.layoutFeatureLegend(
    [
      { name: "Active site", colour: "#ff0000" },
      { name: "Transmembrane helix", colour: "#0080ff" },
      { name: "Binding region", colour: "#00aa44" }
    ],
    50,
    (text) => text.length * 7,
    12
  );
  assert.equal(layout.items.length, 3);
  assert.equal(layout.width, 172);
  assert.equal(layout.height, 77);
  assert.deepEqual(Array.from(layout.items, (item) => item.x), [layout.padding, layout.padding, layout.padding]);
  assert.deepEqual(Array.from(layout.items, (item) => item.y), [0, 19, 38]);
}

{
  const colour = (red, green, blue) => ({
    getRed$: () => red,
    getGreen$: () => green,
    getBlue$: () => blue
  });
  const feature = (type, begin, end, paint) => ({
    getType$: () => type,
    getBegin$: () => begin,
    getEnd$: () => end,
    paint
  });
  const activeSite = feature("Active site", 2, 3, colour(255, 0, 0));
  const duplicateActiveSite = feature("Active site", 6, 7, colour(255, 0, 0));
  const bindingRegion = feature("Binding region", 4, 5, colour(0, 170, 68));
  const outsideRange = feature("Outside", 20, 25, colour(0, 0, 255));
  const sequence = {
    getSequenceFeatures$: () => [activeSite, duplicateActiveSite, bindingRegion, outsideRange],
    findIndex$I: (position) => position
  };
  const renderer = {
    getRenderOrder$: () => ["Binding region", "Active site", "Outside"],
    showFeatureOfType$S: () => true,
    featureGroupNotShown$jalview_datamodel_SequenceFeature: () => false,
    isVisible$jalview_datamodel_SequenceFeature: () => true,
    getFeatureStyle$S: () => ({}),
    getColor$jalview_datamodel_SequenceFeature$jalview_api_FeatureColourI: (item) => item.paint
  };
  const entries = context.window.PHGOJalviewBridge.testHooks.collectFeatureLegendEntries(
    { getFeatureRenderer$: () => renderer },
    null,
    { getSequenceAt$I: () => sequence },
    [{ block: { columnStartBoundary: 0, columnEndBoundary: 8, visibleColumnCount: 8 }, indexes: [0] }],
    { showFeatures: true }
  );
  assert.deepEqual(
    Array.from(entries, (entry) => [entry.name, entry.colour]),
    [["Binding region", "#00aa44"], ["Active site", "#ff0000"]]
  );
  assert.equal(
    context.window.PHGOJalviewBridge.testHooks.collectFeatureLegendEntries(
      { getFeatureRenderer$: () => renderer },
      null,
      { getSequenceAt$I: () => sequence },
      [{ block: { columnStartBoundary: 0, columnEndBoundary: 8, visibleColumnCount: 8 }, indexes: [0] }],
      { showFeatures: false }
    ).length,
    0
  );
}

{
  const colours = context.window.PHGOJalviewBridge.testHooks.featureCellColours(
    null,
    null,
    { getCharAt$I: () => "-", getLength$: () => 1 },
    0,
    { showFeatures: true }
  );
  assert.deepEqual(Array.from(colours), []);
}
