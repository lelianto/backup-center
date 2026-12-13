package postgres
import (
 "context"
 "os"
 "os/exec"
 "path/filepath"
 "testing"
 "time"
 "github.com/lelianto/backup-center/internal/backup"
)
func TestLivePostgres(t *testing.T){
 if os.Getenv("BACKUP_CENTER_INTEGRATION")!="1"{t.Skip("requires disposable TLS PostgreSQL fixture")}
 ctx,cancel:=context.WithTimeout(context.Background(),time.Minute)
 defer cancel()
 dest:=filepath.Join(t.TempDir(),"test.dump")
 result,err:=backup.Run(ctx,Source{},dest)
 if err!=nil{t.Fatal(err)}
 if result.Bytes==0{t.Fatal("empty archive")}
 if err:=exec.CommandContext(ctx,"pg_restore","--list",dest).Run();err!=nil{t.Fatal("invalid archive",err)}
}
