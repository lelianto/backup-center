import {schedules} from "./schedules";
export async function mutateSchedule(body:unknown){
 if(!body||typeof body!=="object")throw Error("Invalid request");
 const b=body as Record<string,unknown>;
 const key=process.env.SENDMQ_API_KEY,target=process.env.BACKUP_PUBLIC_URL,token=process.env.BACKUP_WORKER_TOKEN;
 if(!key||!target||!token||!target.startsWith("https://"))throw Error("Not configured");
 let path="/v1/schedules",method="POST",payload:Record<string,unknown>|undefined;
 if(b.action==="create"){
 if(typeof b.expression!=="string"||b.expression.length>200||typeof b.timezone!=="string"||b.timezone.length>100)throw Error("Invalid schedule");
 payload={schedule_type:"cron",expression:b.expression,timezone:b.timezone,url:target,method:"POST",status:"paused",headers:{Authorization:"Bearer "+token}};
 }else{
 if(typeof b.id!=="string"||!/^[a-zA-Z0-9_-]{1,128}$/.test(b.id)||!(await schedules()).some(s=>s.id===b.id))throw Error("Unknown schedule");
 path+="/"+encodeURIComponent(b.id);
 if(b.action==="delete"){method="DELETE"}
 else if(b.action==="pause"){method="PATCH";payload={status:"paused"}}
 else if(b.action==="resume"){method="PATCH";if(typeof b.successfulRunId!=="string"||!b.successfulRunId)throw Error("Successful test run required");payload={status:"active",successful_run_id:b.successfulRunId}}
 else if(b.action==="update"){if(typeof b.expression!=="string"||b.expression.length>200||typeof b.timezone!=="string"||b.timezone.length>100)throw Error("Invalid schedule");method="PATCH";payload={expression:b.expression,timezone:b.timezone}}
 else throw Error("Invalid action");
 }
 const r=await fetch("https://sendmq.com"+path,{method,headers:{"X-API-Key":key,"Content-Type":"application/json"},body:payload?JSON.stringify(payload):undefined,redirect:"error",signal:AbortSignal.timeout(15000)});
 if(!r.ok)throw Error("SendMQ rejected request");
 return {accepted:true};
}
