import {NextRequest,NextResponse} from "next/server";
import {store} from "../../../lib/store";
import {readdir,readFile} from "node:fs/promises";
import {join} from "node:path";
import {execFile} from "node:child_process";
import {promisify} from "node:util";
export const runtime="nodejs";
export const dynamic="force-dynamic";
const run=promisify(execFile);
function json(value:unknown,status=200){return NextResponse.json(value,{status,headers:{"Cache-Control":"no-store"}})}
export async function GET(req:NextRequest){
 try{
 const view=req.nextUrl.searchParams.get("view");
 const dir=process.env.BACKUP_STATE_DIR;
 if(!dir)return json({error:"State directory not configured"},503);
 if(view==="inventory")return json({connections:process.env.BACKUP_SOURCE?[{name:process.env.BACKUP_PROJECT_NAME||"Configured worker",type:process.env.BACKUP_SOURCE,configuration:"server-managed"}]:[]});
 if(view==="history"){
 const page=Number(req.nextUrl.searchParams.get("page")||"1");
 if(!Number.isSafeInteger(page)||page<1||page>100000)return json({error:"Invalid page"},400);
 const names=(await readdir(dir)).filter(n=>/^[a-zA-Z0-9_-]{1,100}\.json$/.test(n));
 const records=[];
 for(const name of names){try{const r=JSON.parse(await readFile(join(dir,name),"utf8"));if(r.ID===name.slice(0,-5)&&["running","failed","succeeded"].includes(r.Status))records.push({ID:r.ID,Status:r.Status,Started:r.Started,Finished:r.Finished});}catch{/* incomplete record */}}
 const db=store();
 try{
 db.exec("BEGIN IMMEDIATE");
 try{
 const up=db.prepare("INSERT INTO executions(id,status,started,finished) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,started=excluded.started,finished=excluded.finished WHERE executions.status='running'");
 for(const r of records){if(typeof r.Started==="string"&&typeof r.Finished==="string")up.run(r.ID,r.Status,r.Started,r.Finished)}
 db.exec("COMMIT");
 }catch(e){db.exec("ROLLBACK");throw e}
 const items=db.prepare("SELECT id AS ID,status AS Status,started AS Started,finished AS Finished FROM executions ORDER BY started DESC,id LIMIT 20 OFFSET ?").all((page-1)*20);
 const count=db.prepare("SELECT count(*) AS total FROM executions").get() as {total:number};
 return json({items,total:count.total,page});
 }finally{db.close()}
 }
 if(view==="storage"){
 const remote=process.env.BACKUP_REMOTE;
 if(!remote||!/^[A-Za-z0-9_-]+:[A-Za-z0-9_/-]*$/.test(remote))return json({error:"Remote not configured"},503);
 const {stdout}=await run("rclone",["about",remote.split(":")[0]+":","--json"],{timeout:15000,maxBuffer:65536});
 const data=JSON.parse(stdout);
 return json({total:data.total??null,used:data.used??null,free:data.free??null});
 }
 if(view==="policy"){
 const db=store();try{const row=db.prepare("SELECT value FROM settings WHERE key=?").get("retention") as {value:string}|undefined;return json(row?JSON.parse(row.value):{days:30,minKeep:2,configured:false});}finally{db.close()}
 }
 return json({error:"Unknown view"},400);
 }catch{return json({error:"Management data unavailable"},503)}
}
export async function POST(req:NextRequest){
 if(!process.env.DASHBOARD_ORIGIN||req.headers.get("origin")!==process.env.DASHBOARD_ORIGIN||req.headers.get("x-backup-action")!=="manage")return json({error:"Invalid origin"},403);
 try{
 const body=await req.json();
 if(body.action!=="retention-policy"||!Number.isInteger(body.days)||body.days<1||body.days>3650||!Number.isInteger(body.minKeep)||body.minKeep<2||body.minKeep>1000)return json({error:"Invalid policy"},400);
 const db=store();try{db.prepare("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value").run("retention",JSON.stringify({days:body.days,minKeep:body.minKeep,configured:true}));}finally{db.close()}
 return json({saved:true,automaticDeletion:false});
 }catch{return json({error:"Policy save failed"},503)}
}
