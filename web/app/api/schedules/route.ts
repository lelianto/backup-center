import {NextResponse} from "next/server";
import {schedules} from "../../../lib/schedules";
export const dynamic="force-dynamic";
export async function GET(){
 try{return NextResponse.json({items:await schedules()},{headers:{"Cache-Control":"no-store"}})}
 catch{return NextResponse.json({error:"Scheduling unavailable"},{status:503})}
}
