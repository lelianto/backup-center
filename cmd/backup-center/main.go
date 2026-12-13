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
 if len(os.Args)<2 || os.Args[1]!="import" {return fmt.Errorf("usage: backup-center import -input FILE -output FILE")}
 fs:=flag.NewFlagSet("import",flag.ContinueOnError)
 in:=fs.String("input","","existing local export")
 out:=fs.String("output","","new local backup file")
 if err:=fs.Parse(os.Args[2:]);err!=nil{return err}
 if *in=="" || *out=="" || fs.NArg()!=0{return fmt.Errorf("input and output required")}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt)
 defer stop()
 result,err:=backup.Run(ctx,input{*in},*out)
 if err!=nil{return err}
 return json.NewEncoder(os.Stdout).Encode(result)
}
func main(){if err:=run();err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}}
