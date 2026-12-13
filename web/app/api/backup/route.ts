import { NextRequest, NextResponse } from "next/server";
export const runtime="nodejs";
export const dynamic="force-dynamic";
async function proxy(req:NextRequest){
 const id=req.nextUrl.searchParams.get("id")||"";
 if(!/^[a-zA-Z0-9_-]{1,100}$/.test(id))return NextResponse.json({error:"Invalid execution ID"},{status:400});
 if(req.method==="POST" && (req.headers.get("origin")!==process.env.DASHBOARD_ORIGIN || req.headers.get("x-backup-action")!=="run"))return NextResponse.json({error:"Invalid origin"},{status:403});
 const token=process.env.BACKUP_WORKER_TOKEN;
 if(!token)return NextResponse.json({error:"Worker not configured"},{status:503});
 try{
 const result=await fetch("http://127.0.0.1:8080/backup",{method:req.method,headers:{Authorization:"Bearer "+token,"Idempotency-Key":id},cache:"no-store",signal:AbortSignal.timeout(31*60*1000)});
 return new NextResponse(await result.text(),{status:result.status,headers:{"Content-Type":"text/plain","Cache-Control":"no-store"}});
 }catch{return NextResponse.json({error:"Worker unavailable or request timed out; check execution ID before retrying"},{status:502});}
}
export const GET=proxy;
export const POST=proxy;
