import type { HTMLAttributes } from "react";
import { clsx } from "clsx";
import { twMerge } from "tailwind-merge";
export function Card({className,...props}:HTMLAttributes<HTMLDivElement>){
 return <div className={twMerge(clsx("rounded-xl border border-raft-line bg-raft-panel p-5 shadow-sm",className))} {...props}/>;
}
