import { NextRequest, NextResponse } from "next/server";
import {dbraftEnv} from "./lib/env";
async function equal(a:string,b:string){
 const enc=new TextEncoder();
 const [x,y]=await Promise.all([crypto.subtle.digest("SHA-256",enc.encode(a)),crypto.subtle.digest("SHA-256",enc.encode(b))]);
 let diff=0;const u=new Uint8Array(x),v=new Uint8Array(y);
 for(let i=0;i<u.length;i++)diff|=u[i]^v[i];
 return diff===0;
}
export async function proxy(req:NextRequest){
 if(req.method==="POST" && /^\/api\/delivery\/managed-[a-f0-9-]{36}$/.test(req.nextUrl.pathname))return NextResponse.next();
 const password=dbraftEnv("DASHBOARD_PASSWORD", "DASHBOARD_PASSWORD");
 if(!password || password.length<32)return new NextResponse("Dashboard not configured",{status:503});
 const expected="Basic "+btoa("admin:"+password);
 if(!await equal(req.headers.get("authorization")||"",expected))
 return new NextResponse("Authentication required",{status:401,headers:{"WWW-Authenticate":'Basic realm="DBRaft"',"Cache-Control":"no-store"}});
 return NextResponse.next();
}
export const config={matcher:["/((?!_next/static|_next/image|favicon.ico).*)"]};
