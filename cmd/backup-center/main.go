package main

import (
 "context"
 "encoding/json"
 "errors"
 "flag"
 "fmt"
 "io"
 "os"
 "os/signal"
 "net"
 "net/http"
 "time"
 "github.com/lelianto/backup-center/internal/worker"
 "github.com/lelianto/backup-center/internal/mongo"
 "github.com/lelianto/backup-center/internal/backup"
 "github.com/lelianto/backup-center/internal/postgres"
 "github.com/lelianto/backup-center/internal/remote"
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
 if len(os.Args)<2 {fmt.Fprint(os.Stderr, usage);return fmt.Errorf("command required")}
 mode:=os.Args[1]
 if mode=="-h" || mode=="--help" || mode=="help"{fmt.Print(usage);return nil}
 if mode=="backup"{return runBackup(os.Args[2:])}
 if mode=="serve"{return serve()}
 if mode=="verify" || mode=="restore-archive"{return runRecovery(mode)}
 if mode=="remote-postgres" || mode=="remote-supabase" || mode=="remote-mongo" {return runRemote(mode)}
 if mode!="import" && mode!="postgres" && mode!="supabase" && mode!="mongo" {return fmt.Errorf("unknown command")}
 fs:=flag.NewFlagSet(mode,flag.ContinueOnError)
 in:=fs.String("input","","existing local export")
 out:=fs.String("output","","new local backup file")
 if err:=fs.Parse(os.Args[2:]);err!=nil{return err}
 if *out=="" || fs.NArg()!=0 || (mode=="import" && *in=="") || (mode!="import" && *in!=""){return fmt.Errorf("invalid input/output flags")}
 var src backup.Source=input{*in}
 if mode!="import"{src=databaseSource(mode)}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt)
 defer stop()
 result,err:=backup.Run(ctx,src,*out)
 if err!=nil{return err}
 return json.NewEncoder(os.Stdout).Encode(result)
}
func main(){if err:=run();err!=nil && !errors.Is(err,flag.ErrHelp){fmt.Fprintln(os.Stderr,err);os.Exit(1)}}

func runRemote(mode string) error {
 fs:=flag.NewFlagSet(mode,flag.ContinueOnError)
 name:=fs.String("name","","unique encrypted backup name ending in .age")
 if err:=fs.Parse(os.Args[2:]);err!=nil{return err}
 if *name=="" || fs.NArg()!=0{return fmt.Errorf("name required")}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt)
 defer stop()
 result,err:=remote.Run(ctx,databaseSource(mode),os.Getenv("BACKUP_AGE_RECIPIENT"),os.Getenv("BACKUP_REMOTE"),*name)
 if err!=nil{return err}
 return json.NewEncoder(os.Stdout).Encode(result)
}

func runRecovery(mode string)error{
 fs:=flag.NewFlagSet(mode,flag.ContinueOnError)
 manifest:=fs.String("manifest","","trusted local manifest")
 identity:=fs.String("identity","","age identity file")
 output:=fs.String("output","","new local dump")
 if err:=fs.Parse(os.Args[2:]);err!=nil{return err}
 if fs.NArg()!=0{return fmt.Errorf("unexpected arguments")}
 m,err:=remote.LoadManifest(*manifest);if err!=nil{return err}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt);defer stop()
 if mode=="verify"{return remote.Verify(ctx,m)}
 r,err:=remote.RestoreArchive(ctx,m,*identity,*output);if err!=nil{return err}
 return json.NewEncoder(os.Stdout).Encode(r)
}

func serve() error {
	source := os.Getenv("BACKUP_SOURCE")
	if source != "postgres" && source != "supabase" && source != "mongo" {
		return fmt.Errorf("invalid BACKUP_SOURCE")
	}
	stateDir := os.Getenv("BACKUP_STATE_DIR")
	lock, err := worker.LockStateDirectory(stateDir)
	if err != nil {
		return fmt.Errorf("cannot acquire worker state lock: %w", err)
	}
	defer lock.Close()
	catalog := remote.Catalog{Destination: os.Getenv("BACKUP_REMOTE")}
	w, err := worker.New(os.Getenv("BACKUP_WORKER_TOKEN"), stateDir, func(ctx context.Context, id string, beforeUpload func() error) error {
		_, e := remote.RunWithUploadCheck(ctx, databaseSource(os.Getenv("BACKUP_SOURCE")), os.Getenv("BACKUP_AGE_RECIPIENT"), os.Getenv("BACKUP_REMOTE"), id+".age", beforeUpload)
		return e
	})
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/backup", w)
	if token := os.Getenv("BACKUP_MANAGEMENT_TOKEN"); token != "" {
		if len(token) < 32 || token == os.Getenv("BACKUP_WORKER_TOKEN") {
			return fmt.Errorf("independent BACKUP_MANAGEMENT_TOKEN required")
		}
		mux.Handle("/manage/", w.Management(token, catalog))
	}
	addr := os.Getenv("BACKUP_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 31 * time.Minute, IdleTimeout: 30 * time.Second}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, stop := context.WithCancel(context.Background())
	done, err := w.StartRecovery(ctx, catalog.Reconcile)
	if err != nil {
		stop()
		return err
	}
	defer func() {
		stop()
		<-done
	}()
	return srv.Serve(listener)
}

func databaseSource(mode string)backup.Source{
 if mode=="mongo" || mode=="remote-mongo"{return mongo.Source{}}
 return postgres.Source{Supabase:mode=="supabase" || mode=="remote-supabase"}
}
