import {chromium} from 'playwright';
import assert from 'node:assert/strict';
const base=process.env.QIZHAN_TEST_URL||'http://127.0.0.1:8095';
const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
try {
 const context=await browser.newContext({serviceWorkers:'block'});await context.request.get(base+'/test/login');
 const page=await context.newPage();
 await page.route('**/codex/api/devices',r=>r.fulfill({json:[
  {online:true,device:{id:'agy-test',name:'AGY WSL',info:{provider:'agy',ready:true,projects:['/tmp'],capabilities:['agy-acp']}}},
  {online:true,device:{id:'codex-test',name:'CODEX ONLY',info:{ready:true,projects:['/tmp']}}}
 ]}));
 await page.route('**/codex/api/rpc',r=>{const p=r.request().postDataJSON();return r.fulfill({json:{result:p.rpc.method==='bridge/projects'?{snapshot:'s',directories:[]}:p.rpc.method==='bridge/state'?{pending:[],queue:[]}:{data:[]}}})});
 await page.goto(base+'/codex/?provider=agy');
 await page.getByText('agy 遥控台',{exact:true}).waitFor();
 // The shell title renders before the asynchronous device request completes.
 // Keep both provider assertions, but await the actual positive device state.
 await page.getByText('AGY WSL · 在线',{exact:true}).waitFor();
 assert((await page.locator('body').innerText()).includes('AGY WSL'));
 assert(!(await page.locator('body').innerText()).includes('CODEX ONLY'));
 await page.getByRole('button',{name:'连接新电脑',exact:true}).click();
 await page.getByRole('heading',{name:'绑定 agy 设备'}).waitFor();
 console.log('PASS agy console label, isolated device list and dedicated setup');
}finally{await browser.close()}
