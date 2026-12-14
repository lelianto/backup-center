"use client";
import {useState,useEffect} from "react";
import {Card} from "./ui/card";
type RecordItem={ID:string;Status:string;Started:string;Finished:string};
type History={items:RecordItem[];total:number;page:number};
type Quota={total:number|null;used:number|null;free:number|null};
type Inventory={connections:{name:string;type:string;configuration:string}[]};
async function load<T>(view:string):Promise<T>{const r=await fetch("/api/manage?view="+view,{cache:"no-store"});if(!r.ok)throw new Error("Unavailable");return r.json()}
const fmt=(n:number|null)=>n===null?"Unavailable":(n/1e9).toFixed(2)+" GB";
export function Management(){
 const [inventory,I]=useState<Inventory>();const [quota,Q]=useState<Quota>();const [history,H]=useState<History>();
 const [page,P]=useState(1);const [days,D]=useState(30);const [keep,K]=useState(2);const [message,M]=useState("");
 useEffect(()=>{load<Inventory>("inventory").then(I).catch(()=>I(undefined));load<Quota>("storage").then(Q).catch(()=>Q(undefined));load<{days:number;minKeep:number}>("policy").then(p=>{D(p.days);K(p.minKeep)}).catch(()=>M("Policy unavailable"));},[]);
 useEffect(()=>{H(undefined);let active=true;load<History>("history&page="+page).then(h=>{if(active)H(h)}).catch(()=>{});return()=>{active=false}},[page]);
 async function save(){try{const r=await fetch("/api/manage",{method:"POST",headers:{"Content-Type":"application/json","x-backup-action":"manage"},body:JSON.stringify({action:"retention-policy",days,minKeep:keep})});M(r.ok?"Policy saved; deletion remains disabled":"Save failed")}catch{M("Save failed")}}
 return <section className="space-y-4"><div className="grid gap-4 md:grid-cols-2"><Card><h2 className="font-semibold">Database inventory</h2>{inventory?inventory.connections.map(c=><p key={c.name}>{c.name} · {c.type} · {c.configuration}</p>):<p>Unavailable or loading</p>}</Card><Card><h2 className="font-semibold">Live storage quota</h2>{quota?<p>Used {fmt(quota.used)} / {fmt(quota.total)} · Free {fmt(quota.free)}</p>:<p>Unavailable or loading</p>}</Card></div>
 <Card><h2 className="font-semibold">Execution history</h2>{history?<><div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead><tr><th>ID</th><th>Status</th><th>Started</th></tr></thead><tbody>{history.items.map(r=><tr key={r.ID}><td>{r.ID}</td><td>{r.Status}</td><td>{r.Started}</td></tr>)}</tbody></table></div><p>{history.total} records</p><button disabled={page===1} onClick={()=>P(page-1)}>Previous</button> · <button disabled={page*20>=history.total} onClick={()=>P(page+1)}>Next</button></>:<p>Unavailable or loading</p>}</Card>
 <Card><h2 className="font-semibold">Retention policy</h2><label className="block">Days <input type="number" min={1} value={days} onChange={e=>D(Number(e.target.value))}/></label><label className="block">Minimum verified copies <input type="number" min={2} value={keep} onChange={e=>K(Number(e.target.value))}/></label><button className="rounded bg-teal-700 px-3 py-2 text-white" onClick={save}>Save policy</button><p aria-live="polite">{message}</p><p>Policy metadata only; no automatic deletion.</p></Card></section>
}
