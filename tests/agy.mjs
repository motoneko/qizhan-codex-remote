import {chromium} from 'playwright';
import assert from 'node:assert/strict';
const base=process.env.QIZHAN_TEST_URL||'http://127.0.0.1:8095';
const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
try {
 const context=await browser.newContext({serviceWorkers:'block'});await context.request.get(base+'/test/login');
 const page=await context.newPage();const modes=[];let statusEvent=null;let eventCursor=0;
 await page.route("**/codex/api/events?*",r=>r.fulfill({json:{cursor:++eventCursor,events:statusEvent?[{rpc:{method:"thread/status/changed",params:{threadId:"terminal",status:{type:statusEvent},opened:true,openSource:"terminal"}}}]:[]}}));
 await page.route('**/codex/api/devices',r=>r.fulfill({json:[
  {online:true,device:{id:'agy-test',name:'AGY WSL',info:{provider:'agy',ready:true,projects:['/tmp'],capabilities:['agy-acp']}}},
  {online:true,device:{id:'codex-test',name:'CODEX ONLY',info:{ready:true,projects:['/tmp']}}}
 ]}));
 await page.route('**/codex/api/rpc',r=>{const p=r.request().postDataJSON();if(p.rpc.method==='bridge/projects')modes.push(p.rpc.params.mode);return r.fulfill({json:{result:p.rpc.method==='bridge/projects'?{snapshot:'s',directories:[{path:'/tmp/agy-project',count:2}]}:p.rpc.method==='bridge/project/threads'?{data:[{id:'terminal',cwd:'/tmp/agy-project',name:'终端会话',opened:true,openSource:'terminal',status:{type:'unknown'}},{id:'running',cwd:'/tmp/agy-project',name:'执行会话',opened:true,status:{type:'active'}}]}:p.rpc.method==='bridge/state'?{pending:[],queue:[]}:{data:[]}}})});
 await page.goto(base+'/codex/?provider=agy');
 await page.getByText('agy 遥控台',{exact:true}).waitFor();
 // The shell title renders before the asynchronous device request completes.
 // Keep both provider assertions, but await the actual positive device state.
 await page.getByText('AGY WSL · 在线',{exact:true}).waitFor();
 assert((await page.locator('body').innerText()).includes('AGY WSL'));
 assert(!(await page.locator('body').innerText()).includes('CODEX ONLY'));
 await page.getByRole('button',{name:/\/tmp\/agy-project/}).waitFor();
 assert.equal(modes.at(-1),'loaded');
 await page.getByRole('button',{name:/\/tmp\/agy-project/}).click();
 await page.getByRole('button',{name:/终端会话.*状态未上报.*已打开/}).waitFor();
 await page.getByRole('button',{name:/执行会话.*运行中.*已打开/}).waitFor();
 statusEvent='idle';
 await page.getByRole('button',{name:/终端会话.*空闲.*已打开/}).waitFor();
 statusEvent='active';
 await page.getByRole('button',{name:/终端会话.*运行中.*已打开/}).waitFor();
 statusEvent='idle';
 await page.getByRole('button',{name:/终端会话.*空闲.*已打开/}).waitFor();
 await page.getByRole('button',{name:'连接新电脑',exact:true}).click();
 await page.getByRole('heading',{name:'绑定 agy 设备'}).waitFor();
 console.log('PASS agy console label, isolated device list and dedicated setup');
}finally{await browser.close()}
