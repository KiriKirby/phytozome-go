const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const {chromium}=require('../.cache/msa-browser-test/node_modules/playwright');
(async()=>{
 const output=path.resolve(__dirname,'../.cache');
 const log=fs.readFileSync(process.env.PHGO_MSA_AUDIT_LOG||path.join(output,'msa-audit-server3.log'),'utf8');
 const url=log.match(/TREE_AUDIT_URL=(http:\/\/127\.0\.0\.1:\d+\/sessions\/audit)/)[1];
 const browser=await chromium.launch({channel:'msedge',headless:true});
 try {
  const page=await browser.newPage({viewport:{width:1500,height:1000},acceptDownloads:true});
  const errors=[];page.on('pageerror',e=>errors.push(String(e)));
  await page.addInitScript(()=>{window.showSaveFilePicker=undefined;});
  await page.goto(url);
  await page.waitForFunction(()=>typeof window.__PHGO_EXPORT_TREE__==='function');
  await page.waitForTimeout(2000);
  console.log('roles',await page.locator('button:visible').evaluateAll(es=>es.map(e=>({text:e.textContent,role:e.getAttribute('role'),aria:e.getAttribute('aria-label')}))));
  await page.getByRole('tab',{name:/^File/}).click();
  console.log('file controls',await page.locator('button:visible').allTextContents());
  for(const format of ['SVG','PNG','PDF']){
   await page.locator('button:visible').filter({hasText:/^Export$/}).first().click();
   const downloadPromise=page.waitForEvent('download',{timeout:60000});
   const start=Date.now();
   await page.getByRole('menuitem',{name:new RegExp('^'+format)}).click();
   const download=await downloadPromise, dest=path.join(output,'tree-audit.'+format.toLowerCase());
   await download.saveAs(dest);
   const data=fs.readFileSync(dest);
   if(format==='PNG')assert.deepEqual([...data.subarray(0,8)],[137,80,78,71,13,10,26,10]);
   if(format==='PDF')assert.equal(data.subarray(0,5).toString(),'%PDF-');
   console.log('PASS tree export',format,data.length,Date.now()-start,'ms');
  }
  await page.screenshot({path:path.join(output,'tree-page.png')});
  // Stress the same export bridge with a wide, detailed scene. The bitmap
  // must remain within budget and consecutive clicks must share one job.
  for(const format of ['png','pdf']){
   const downloading=page.waitForEvent('download',{timeout:60000});
   const report=await page.evaluate(async format=>{
    const width=50000,height=2000;
    const svgString=`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}"><rect width="50000" height="2000" fill="white"/>`+Array.from({length:4000},(_,i)=>`<path d="M10 ${i%1900}H${100+i*12}" stroke="black"/><text x="${100+i*12}" y="${i%1900}" font-size="12">Taxon ${i}</text>`).join('')+'</svg>';
    let ticks=0,maxPause=0,last=performance.now();
    const timer=setInterval(()=>{const now=performance.now();maxPause=Math.max(maxPause,now-last);last=now;ticks++;},20);
    const request={format,svgString,width,height,bgColor:'white',baseName:'tree-stress'};
    const first=window.__PHGO_EXPORT_TREE__(request),second=window.__PHGO_EXPORT_TREE__(request);
    const shared=first===second,busy=!!document.querySelector('[role=status]');
    const start=performance.now();await first;clearInterval(timer);
    return {shared,busy,ticks,maxPause:Math.round(maxPause),ms:Math.round(performance.now()-start)};
   },format);
   const downloaded=await downloading,dest=path.join(output,'tree-stress.'+format);await downloaded.saveAs(dest);
   assert.ok(report.shared&&report.busy&&report.ticks>0,'export must lock duplicates and paint a busy state');
   if(format==='png'){const data=fs.readFileSync(dest),w=data.readUInt32BE(16),h=data.readUInt32BE(20);assert.ok(w<=16384&&h<=16384&&w*h<=32010000);report.dimensions=[w,h];}
   console.log('PASS wide tree stress',format,JSON.stringify(report));
  }
  assert.deepEqual(errors,[]);console.log('TREE AUDIT COMPLETE');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
