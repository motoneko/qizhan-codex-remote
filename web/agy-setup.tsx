import React, {useState} from "react";
import {Button, Input} from "animal-island-ui";
import {api} from "./api";
export function AgySetup({control,onUnlock,onClose}:{control:boolean;onUnlock:()=>void;onClose:()=>void}){
 const [name,setName]=useState("我的 agy 电脑"),[code,setCode]=useState(""),[error,setError]=useState("");
 return <section className="card"><h2>绑定 agy 设备</h2><p>电脑需已安装并登录 agy，以及最新版 qizhan-agent。agy 使用独立配置，不会覆盖 Codex 绑定。</p><Input value={name} onChange={e=>setName(e.target.value)} aria-label="agy 设备名称"/><Button onClick={async()=>{if(!control){onUnlock();return;}try{const r=await api("pair",{name});setCode(r.code);setError("");}catch(e:any){setError(e.message)}}}>生成一次性配对码</Button>{code&&<><p>配对码五分钟内有效，仅能使用一次；在终端提示时粘贴。</p><code>{code}</code><pre>qizhan-agent pair --provider agy --config ~/.qizhan-agy/agent.json --projects "$PWD"</pre><p>完成后启动连接：</p><pre>qizhan-agent run --config ~/.qizhan-agy/agent.json</pre></>}{error&&<p role="alert">{error}</p>}<Button onClick={onClose}>返回遥控台</Button></section>
}
