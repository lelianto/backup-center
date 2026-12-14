type Schedule={id:string;target_url:string;expression:string;timezone:string;status:string;sync_status:string};
export async function schedules():Promise<Schedule[]>{
 const key=process.env.SENDMQ_API_KEY;
 const target=process.env.BACKUP_PUBLIC_URL;
 if(!key||!target||!target.startsWith("https://"))throw new Error("Scheduling not configured");
 const r=await fetch("https://sendmq.com/v1/schedules",{headers:{"X-API-Key":key},cache:"no-store",redirect:"error",signal:AbortSignal.timeout(15000)});
 if(!r.ok)throw new Error("SendMQ unavailable");
 const data=await r.json();
 if(!Array.isArray(data.schedules))throw new Error("Invalid response");
 return data.schedules.filter((s:Schedule)=>s.target_url===target).map((s:Schedule)=>({id:s.id,target_url:s.target_url,expression:s.expression,timezone:s.timezone,status:s.status,sync_status:s.sync_status}));
}
