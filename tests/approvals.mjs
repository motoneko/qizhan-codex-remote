import { chromium } from 'playwright';
import assert from 'node:assert/strict';
const base=process.env.QIZHAN_TEST_URL||'http://127.0.0.1:8095';
const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
try {
 for (const provider of ['codex','agy']) {
  const context=await browser.newContext({serviceWorkers:'block'});
  await context.request.get(base+'/test/login');
  const page=await context.newPage(), errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  const thread={id:'t',cwd:'/fixture',name:'Approval fixture',status:{type:'idle'}};
  const approval={id:7,method:'item/commandExecution/requestApproval',params:{threadId:'t',turnId:'turn',command:'printf fixture',reason:'Fixture approval'}};
  let pending=[approval], freeze=false, release, capturedResolve, answered=false;
  const captured=new Promise(resolve=>{capturedResolve=resolve});
  await page.route('**/codex/api/devices',r=>r.fulfill({json:[{online:true,device:{id:'device',name:'Fixture',info:{provider,ready:true,projects:[thread.cwd],capabilities:['new-session-full-access']}}}]}));
  await page.route('**/codex/api/session',r=>r.fulfill({json:{control:true}}));
  await page.route('**/codex/api/events?*',r=>r.fulfill({json:{events:[],cursor:0}}));
  await page.route('**/codex/api/rpc',async route=>{
   const {rpc}=route.request().postDataJSON();let result={};
   switch(rpc.method){
    case 'bridge/projects':result={snapshot:'s',directories:[{path:thread.cwd,count:1}]};break;
    case 'bridge/project/threads':result={data:[thread]};break;
    case 'thread/read':result={thread};break;
    case 'thread/turns/list':result={data:[{id:'turn',status:'completed',items:[]}]};break;
    case 'bridge/state':{
     result={pending:[...pending],queue:[]};
     if(freeze){freeze=false;capturedResolve();await new Promise(resolve=>{release=resolve})}
     break;
    }
    case 'bridge/respond':pending=[];answered=true;break;
   }
   await route.fulfill({json:{result}});
  });
  await page.goto(base+'/codex/'+(provider==='agy'?'?provider=agy':''));
  await page.locator('.directory-toggle').click();
  await page.getByRole('button',{name:/Approval fixture/}).click();
  await page.locator('.approval').waitFor();
  await page.getByRole('button',{name:'新建会话',exact:true}).click();
  await page.getByText(provider==='agy'?/新会话默认免审批.*--dangerously-skip-permissions/:/新会话默认免审批.*--yolo/).waitFor();
  await page.getByRole('dialog').getByRole('button',{name:'取消',exact:true}).click();
  freeze=true;
  await Promise.race([captured,new Promise((_,reject)=>setTimeout(()=>reject(Error('state was not refreshed')),15000))]);
  await page.locator('.approval').getByRole('button',{name:'仅批准本次',exact:true}).click();
  await page.locator('.approval').waitFor({state:'detached'});
  assert.equal(answered,true);
  release();
  await page.waitForTimeout(500);
  assert.equal(await page.locator('.approval').count(),0,'late state response must not resurrect answered approval');
  // Simulate a missed native resolution event: periodic state still reconciles it.
  pending=[{...approval,id:8}];
  await page.locator('.approval').waitFor({timeout:15000});
  pending=[];
  await page.locator('.approval').waitFor({state:'detached',timeout:15000});
  assert.deepEqual(errors,[]);
  await context.close();
 }
 console.log('PASS Codex and agy answered approval races and missed-event reconciliation');
} finally {await browser.close()}
