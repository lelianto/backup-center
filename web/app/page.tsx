"use client";
import {useState} from "react";
import {Card} from "../components/ui/card";
export default function Page(){
 const [id,setId]=useState("");
 const [result,setResult]=useState("");
 const [busy,setBusy]=useState(false);
 async function action(method:string){
 setBusy(true);
 try{const r=await fetch("/api/backup?id="+encodeURIComponent(id),{method,headers:{"x-backup-action":"run"}});setResult(await r.text());}catch{setResult("Request failed; check execution status before retrying.");}finally{setBusy(false);}
 }
 return <main className="mx-auto max-w-6xl space-y-6 p-6 md:p-10">
 <header><p className="text-sm font-semibold text-teal-700">BACKUP CENTER / CONTROL PLANE</p><h1 className="mt-2 text-3xl font-bold">Overview</h1><p className="text-slate-500">Self-hosted encrypted database backups</p></header>
 <div className="grid gap-4 md:grid-cols-3">
 {["Database connections","Storage monitoring","Scheduling"].map((name,i)=><Card key={name}><h2 className="font-semibold">{name}</h2><p className="mt-3 text-sm text-slate-500">{["Configured on worker host; connection inventory not available yet.","Live quota and usage not connected.","Configure recurring jobs in SendMQ."][i]}</p></Card>)}
 </div>
 <Card><h2 className="text-lg font-semibold">Backup execution</h2><p className="mb-4 text-sm text-slate-500">Use the same execution ID to check or replay an existing job.</p><label htmlFor="execution" className="block text-sm font-medium">Execution ID</label><input id="execution" className="my-2 w-full rounded-md border p-2" value={id} onChange={e=>setId(e.target.value)} placeholder="project-20261214"/>
 <div className="flex flex-wrap gap-2"><button disabled={busy||!id} onClick={()=>action("POST")} className="rounded-md bg-teal-700 px-4 py-2 text-white">Run backup</button><button disabled={busy||!id} onClick={()=>action("GET")} className="rounded-md border px-4 py-2">Check execution</button></div>
 <pre aria-live="polite" className="mt-4 whitespace-pre-wrap break-all rounded-md bg-slate-100 p-3 text-sm">{busy?"Request in progress…":result||"No execution selected"}</pre></Card>
 <div className="grid gap-4 md:grid-cols-2"><Card><h2 className="font-semibold">Recovery</h2><p className="mt-2 text-sm text-slate-500">Use the offline identity and restore-archive CLI. Browser-based recovery is disabled.</p></Card><Card><h2 className="font-semibold">Retention</h2><p className="mt-2 text-sm text-slate-500">Dry-run planner only. No automatic deletion.</p></Card></div>
 </main>;
}
