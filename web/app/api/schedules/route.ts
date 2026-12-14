import {NextResponse} from "next/server";
import {schedules} from "../../../lib/schedules";
export const dynamic="force-dynamic";
export async function GET(){
 try{return NextResponse.json({items:await schedules()},{headers:{"Cache-Control":"no-store"}})}
 catch{return NextResponse.json({error:"Scheduling unavailable"},{status:503})}
}

import {NextRequest} from "next/server";
import {mutateSchedule} from "../../../lib/schedule-mutations";
export async function POST(req:NextRequest){
 if(!process.env.DASHBOARD_ORIGIN||req.headers.get("origin")!==process.env.DASHBOARD_ORIGIN||req.headers.get("x-backup-action")!=="manage")return NextResponse.json({error:"Invalid origin"},{status:403});
 try{return NextResponse.json(await mutateSchedule(await req.json()))}
 catch{return NextResponse.json({error:"Schedule operation failed or outcome unknown; refresh before retrying"},{status:502})}
}
