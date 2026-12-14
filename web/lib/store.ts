import {DatabaseSync} from "node:sqlite";
import {mkdirSync} from "node:fs";
import {join} from "node:path";
export function store(){
 const dir=process.env.BACKUP_STATE_DIR;
 if(!dir)throw new Error("State directory required");
 mkdirSync(dir,{recursive:true,mode:0o700});
 const db=new DatabaseSync(join(dir,"management.sqlite"));
 db.exec("PRAGMA busy_timeout=5000; CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY,value TEXT NOT NULL); CREATE TABLE IF NOT EXISTS executions (id TEXT PRIMARY KEY,status TEXT NOT NULL,started TEXT NOT NULL,finished TEXT NOT NULL)");
 return db;
}
