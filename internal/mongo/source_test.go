package mongo
import("context";"io";"os";"path/filepath";"testing";"time";"github.com/lelianto/backup-center/internal/backup")
func TestMissingConfig(t *testing.T){
 t.Setenv("BACKUP_MONGO_CONFIG","")
 if e:=(Source{}).Export(context.Background(),io.Discard);e==nil{t.Fatal("missing config accepted")}
}
func TestUnsafePermissions(t *testing.T){
 p:=filepath.Join(t.TempDir(),"config")
 if e:=os.WriteFile(p,[]byte("uri: example"),0644);e!=nil{t.Fatal(e)}
 t.Setenv("BACKUP_MONGO_CONFIG",p)
 if _,e:=config();e==nil{t.Fatal("unsafe permissions accepted")}
}
func TestMongoIntegration(t *testing.T){
 if os.Getenv("BACKUP_MONGO_INTEGRATION")!="1"{t.Skip("requires disposable MongoDB and tools")}
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Minute);defer cancel()
 p:=filepath.Join(t.TempDir(),"archive.gz")
 if _,e:=backup.Run(ctx,Source{},p);e!=nil{t.Fatal(e)}
 if e:=ValidateArchive(ctx,p);e!=nil{t.Fatal(e)}
}
