"use client";
import {useEffect,useState} from "react";
import {Card} from "./ui/card";
type Item={id:string;expression:string;timezone:string;status:string;sync_status:string};
export function Schedules(){
 const [items,S]=useState<Item[]>();const [error,E]=useState(false);
 useEffect(()=>{fetch("/api/schedules",{cache:"no-store"}).then(async r=>{if(!r.ok)throw Error();S((await r.json()).items)}).catch(()=>E(true))},[]);
 return <Card><h2 className="font-semibold">SendMQ schedules</h2>{error?<p>Unavailable or not configured</p>:items?items.length?items.map(s=><div key={s.id} className="border-b py-2">{s.expression} · {s.timezone} · {s.status} · {s.sync_status}</div>):<p>No matching schedules</p>:<p>Loading</p>}<p className="text-sm text-slate-500">Read-only until occurrence identity and delivery contract are verified.</p></Card>
}
