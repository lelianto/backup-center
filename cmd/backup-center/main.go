package main

import (
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "io"
 "os"
 "os/signal"
 "github.com/lelianto/backup-center/internal/backup"
 "github.com/lelianto/backup-center/internal/postgres"
)

type input struct { path string }
func (s input) Export(ctx context.Context,w io.Writer) error {
 f,err:=os.Open(s.path)
 if err!=nil{return err}
 defer f.Close()
 buf:=make([]byte,64*1024)
 for {
  if err:=ctx.Err();err!=nil{return err}
  n,err:=f.Read(buf)
  if n>0 {if _,e:=w.Write(buf[:n]);e!=nil{return e}}
  if err==io.EOF{return nil}
  if err!=nil{return err}
 }
}
func run() error {
 if len(os.Args)<2 {return fmt.Errorf("usage: backup-center import|postgres|supabase -output FILE")}
 mode:=os.Args[1]
 if mode!="import" && mode!="postgres" && mode!="supabase" {return fmt.Errorf("unknown command")}
 fs:=flag.NewFlagSet(mode,flag.ContinueOnError)
 in:=fs.String("input","","existing local export")
 out:=fs.String("output","","new local backup file")
 if err:=fs.Parse(os.Args[2:]);err!=nil{return err}
 if *out=="" || fs.NArg()!=0 || (mode=="import" && *in=="") || (mode!="import" && *in!=""){return fmt.Errorf("invalid input/output flags")}
 var src backup.Source=input{*in}
 if mode!="import"{src=postgres.Source{Supabase:mode=="supabase"}}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt)
 defer stop()
 result,err:=backup.Run(ctx,src,*out)
 if err!=nil{return err}
 return json.NewEncoder(os.Stdout).Encode(result)
}
func main(){if err:=run();err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}}
