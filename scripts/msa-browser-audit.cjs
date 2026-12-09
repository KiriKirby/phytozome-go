// Real Edge integration against the opt-in isolated snapshot server.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { chromium } = require('../.cache/msa-browser-test/node_modules/playwright');
const output = path.resolve(__dirname, '../.cache');
const longName = 'A long feature label with many characters to check legend width 中文';
(async () => {
 const log = fs.readFileSync(process.env.PHGO_MSA_AUDIT_LOG || path.join(output,'msa-audit-server2.log'),'utf8');
 const url = log.match(/MSA_AUDIT_URL=(http:\/\/127\.0\.0\.1:\d+\/sessions\/audit\/msa)/)?.[1];
 assert.ok(url, 'Isolated audit URL is required');
 const browser = await chromium.launch({channel:'msedge',headless:true});
 try {
  const page = await browser.newPage({viewport:{width:1500,height:1000},acceptDownloads:true});
  await page.addInitScript(()=>{window.showSaveFilePicker=undefined;});
  const errors=[];
  page.on('pageerror',e=>errors.push(String(e)));
  await page.request.put(url+'/state?reset=true',{data:{}});
  const ready = async () => {
   await page.waitForFunction(()=>window.__PHGOJalviewBridgeAPI?.collectMSAState('audit')?.sequences?.length>0,{},{timeout:90000});
   await page.waitForTimeout(1500);
  };
  await page.goto(url); await ready();
  const initial = await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.collectMSAState('audit'));
  assert.equal(initial.sequences.length,43);
  assert.equal(new Set(initial.sequences.map(s=>s.taxon_id)).size,43);
  const selection = await (await page.request.get(url+'/selection')).json();
  assert.deepEqual(initial.sequences.map(s=>s.taxon_id),selection.rows.map(s=>s.taxon_id));
  await page.screenshot({path:path.join(output,'msa-page.png')});
  const seeded = await page.evaluate((longName)=>{
   const af=window.__PHGOMainAlignmentFrame, al=af.viewport.getAlignment$();
   const FC=Clazz.load('jalview.datamodel.SequenceFeature'), colour=Clazz.load('jalview.schemes.FeatureColour');
   const names=[longName,'second feature'];
   for(let i=0;i<2;i++) al.getSequenceAt$I(41+i).addSequenceFeature$jalview_datamodel_SequenceFeature(Clazz.new_(FC.c$$S$S$I$I$F$S,[names[i],'audit',1,20,1,'audit-group']));
   const fr=af.alignPanel.getFeatureRenderer$(); fr.findAllFeatures$Z(true);
   for(let i=0;i<2;i++)fr.setColour$S$jalview_api_FeatureColourI(names[i],colour.parseJalviewFeatureColour$S(i?'00CC33':'EE2277'));
   af.viewport.setShowSequenceFeatures$Z(true);
   return window.__PHGOJalviewBridgeAPI.collectMSAState('audit');
  },longName);
  assert.equal(seeded.features.length,2);
  await page.keyboard.press('Control+s');
  await page.waitForFunction(async()=> (await (await fetch(location.pathname+'/state')).json()).features?.length===2);
  await page.reload(); await ready();
  const restored=await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.collectMSAState('audit'));
  assert.deepEqual(restored.features,seeded.features,'same-name rows must retain independent features');
  assert.deepEqual(restored.colours,seeded.colours,'feature colour descriptors must survive save/reopen');
  assert.deepEqual(restored.sequences,initial.sequences);
  console.log('PASS: 43 identities and duplicate-name feature/style save roundtrip');
  await page.evaluate(()=>{const af=window.__PHGOMainAlignmentFrame;af.featureSettings_actionPerformed$java_awt_event_ActionEvent(null);af.featureSettings_actionPerformed$java_awt_event_ActionEvent(null);});
  await page.waitForFunction(()=>window.__PHGOMainAlignmentFrame.featureSettings?.isShowing$());
  await page.screenshot({path:path.join(output,'msa-feature-settings.png')});
  await page.evaluate(()=>{const s=window.__PHGOMainAlignmentFrame.featureSettings;s.showPopupMenu$I$S$O$java_awt_Point(1,'second feature',s.fr.getFeatureStyle$S('second feature'),Clazz.new_(java.awt.Point.c$$I$I,[40,40]));});
  await page.getByText('Rename feature...', {exact:true}).first().waitFor({state:'visible'});
  await page.getByText('Delete feature', {exact:true}).first().waitFor({state:'visible'});
  page.once('dialog',d=>d.accept('Renamed feature'));
  await page.getByText('Rename feature...', {exact:true}).first().click();
  const renamed=await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.collectMSAState('audit'));
  assert.ok(renamed.features.some(f=>f.type==='Renamed feature'&&f.taxon_id==='PHGOT000043'));
  await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.editFeatureType(window.__PHGOMainAlignmentFrame.featureSettings,'Renamed feature',true));
  assert.equal(await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.collectMSAState('audit').features.length),1);
  console.log('PASS: feature rename/delete preserve row ownership');
  // Exercise the actual static native colour chooser, including its deferred lock.
  await page.evaluate(()=>{const chooser=Clazz.load('jalview.gui.JalviewColourChooser');chooser.showColourChooser$java_awt_Component$S$java_awt_Color$jalview_gui_JalviewColourChooser_ColourChooserListener(window.__PHGOMainAlignmentFrame.featureSettings,'Audit colour',java.awt.Color.RED,{colourSelected$:()=>{},cancel$:()=>{}});});
  await page.waitForTimeout(800);
  await page.screenshot({path:path.join(output,'msa-colour-chooser.png')});
  await page.keyboard.press('Escape');
  await page.evaluate(()=>{const vp=window.__PHGOMainAlignmentFrame.viewport;vp.setShowBoxes$Z(false);vp.setShowColourText$Z(true);vp.setRenderGaps$Z(true);});
  const windowCount=await page.evaluate(async()=>{
   window.__PHGOMainAlignmentFrame.featureSettings.frame.dispose$();
   await Promise.all(Array.from({length:8},()=>window.__PHGOJalviewBridgeAPI.openMSAExportImageWindowSafe()));
   return document.querySelectorAll('iframe').length;
  });
  assert.equal(windowCount,1,'repeated clicks must open only one export window');
  const frame=await page.locator('iframe.phgo-msaexpor-frame').elementHandle().then(h=>h.contentFrame());
  assert.ok(frame,'export iframe must open');
  await frame.waitForFunction(()=>window.PHGOmsaexpor&&window.PHGOmsaexporPDF);
  const exportReport=await frame.evaluate(async()=>{
   const api=window.PHGOmsaexpor,bridge=parent.__PHGOJalviewBridgeAPI;
   const model=await api.loadModel('audit',bridge),settings=api.normalizeSettings({scale:1});
   const scene=await api.renderScene(model,settings,api.resolveLayout(settings,model),bridge);
   window.__auditScene=scene;
   const report={width:scene.width,height:scene.height,bytes:scene.svg.length,files:[]};
   const host=document.createElement('div');host.innerHTML=scene.svg;document.body.appendChild(host);
   const border=host.querySelector('.msaexpor-feature-legend-frame')||host.querySelector('.msaexpor-feature-legend-border');
   const labels=[...host.querySelectorAll('.msaexpor-feature-legend-label')];
   report.legend=labels.map(label=>({text:label.textContent,box:label.getBBox().toJSON?.()||{x:label.getBBox().x,width:label.getBBox().width}}));
   const label=labels[0],swatch=label?.previousElementSibling,legend=swatch?.previousElementSibling;
   if(legend){const b=legend.getBBox();report.legendBounds={x:b.x,width:b.width};}
   const gaps=[...host.querySelectorAll('text')].filter(t=>/^[-.]+$/.test(t.textContent));
   report.gaps={count:gaps.length,allBlack:gaps.every(t=>t.getAttribute('fill')==='#000000')};
   host.remove();
   for(const format of ['svg','png','pdf']){
    const start=performance.now();
    await api.exportScene(scene,{...settings,format},'audit',{save:async blob=>{
     const bytes=new Uint8Array(await blob.arrayBuffer());
     report.files.push({format,size:blob.size,signature:[...bytes.slice(0,8)],ms:Math.round(performance.now()-start)});
     window.__auditBlobs=window.__auditBlobs||{};window.__auditBlobs[format]=blob;
    }});
   }
   return report;
  });
  console.log('MSA export',JSON.stringify(exportReport));
  assert.ok(exportReport.gaps.count>0&&exportReport.gaps.allBlack,'Colour Text gaps must export black');
  assert.ok(exportReport.legend.length>0&&exportReport.legendBounds,'feature legend is required');
  for(const item of exportReport.legend)assert.ok(item.box.x+item.box.width<=exportReport.legendBounds.x+exportReport.legendBounds.width-4,'legend text must fit measured frame');
  assert.deepEqual(exportReport.files[1].signature,[137,80,78,71,13,10,26,10]);
  assert.equal(String.fromCharCode(...exportReport.files[2].signature).slice(0,5),'%PDF-');
  for(const format of ['svg','png','pdf']){
   const bytes=await frame.evaluate(async format=>Array.from(new Uint8Array(await window.__auditBlobs[format].arrayBuffer())),format);
   fs.writeFileSync(path.join(output,'msa-audit.'+format),Buffer.from(bytes));
  }
  await page.screenshot({path:path.join(output,'msa-export-window.png')});
  console.log('PASS: MSA SVG/PNG/PDF generated and signatures verified');
  assert.deepEqual(errors,[]);
  await page.evaluate(()=>{window.__PHGOMSAExportWindow.frame.dispose$();const af=window.__PHGOMainAlignmentFrame;const g=Clazz.new_(Clazz.load('jalview.datamodel.SequenceGroup').c$,[]);g.addSequence$jalview_datamodel_SequenceI$Z(af.viewport.getAlignment$().getSequenceAt$I(0),false);af.viewport.setSelectionGroup$jalview_datamodel_SequenceGroup(g);});
  const beforeToggle=(await (await page.request.get(url+'/selection')).json()).rows[0].state;
  await page.keyboard.press('Space');
  await page.waitForFunction(async before=>(await (await fetch(location.pathname+'/selection')).json()).rows[0].state!==before,beforeToggle);
  page.once('dialog',d=>d.accept('Keyboard rename'));await page.keyboard.press('F2');
  assert.equal(await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.collectMSAState('audit').sequences[0].display_name),'Keyboard rename');
  console.log('PASS: Space checkbox and F2 rename');
  await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.resetMSAState());await ready();
  const reset=await page.evaluate(()=>window.__PHGOJalviewBridgeAPI.collectMSAState('audit'));
  assert.equal(reset.features.length,0);assert.deepEqual(reset.sequences,initial.sequences);
  console.log('PASS: manual reset clears saved features and sequence edits');
  let applied,appliedResolve;const appliedDone=new Promise(resolve=>{appliedResolve=resolve;});await page.route('**/sessions/audit/msa/apply',async route=>{applied=route.request().postDataJSON();await route.fulfill({json:{accepted:true}});appliedResolve();});
  const applyRequest=page.waitForRequest(r=>r.url().endsWith('/msa/apply')&&r.method()==='POST');
  await page.keyboard.press('Control+r');await applyRequest;await appliedDone;
  assert.equal(applied.rows.length,43);assert.ok(applied.payload_updated_at);
  console.log('PASS: Ctrl+R sends Apply with all stable taxon ids and generation');
  console.log('AUDIT COMPLETE');
 } finally { await browser.close(); }
})().catch(e=>{console.error(e);process.exitCode=1;});
