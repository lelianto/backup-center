package remote
import(
 "context"
 "errors"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
)
type fixture struct{fail bool}
func(s fixture)Export(_ context.Context,w io.Writer)error{
 _,e:=io.WriteString(w,"synthetic secret")
 if s.fail{return errors.New("export failed")};return e
}
func TestPipeline(t *testing.T){
 for _,bin:=range []string{"age","age-keygen","rclone"}{if _,e:=exec.LookPath(bin);e!=nil{t.Skip("missing "+bin)}}
 dir:=t.TempDir()
 key:=filepath.Join(dir,"manifest-key")
 if e:=os.WriteFile(key,[]byte(strings.Repeat("k",32)),0600);e!=nil{t.Fatal(e)}
 t.Setenv("BACKUP_MANIFEST_KEY_FILE",key)
 identity:=filepath.Join(dir,"identity")
 if e:=exec.Command("age-keygen","-o",identity).Run();e!=nil{t.Fatal(e)}
 pub,e:=exec.Command("age-keygen","-y",identity).Output();if e!=nil{t.Fatal(e)}
 t.Setenv("RCLONE_CONFIG_FIXTURE_TYPE","local")
 dest:="fixture:"+dir
 ctx:=context.Background()
 r,e:=Run(ctx,fixture{},strings.TrimSpace(string(pub)),dest,"good.age");if e!=nil{t.Fatal(e)}
 raw,e:=os.ReadFile(filepath.Join(dir,"good.age"));if e!=nil{t.Fatal(e)}
 if strings.Contains(string(raw),"synthetic secret"){t.Fatal("plaintext leaked")}
 m,e:=LoadManifest(filepath.Join(dir,"good.age.json"));if e!=nil{t.Fatal(e)}
 if m.SHA256!=r.SHA256{t.Fatal("manifest mismatch")}
 out:=filepath.Join(dir,"restored")
 if _,e=RestoreArchive(ctx,m,identity,out);e!=nil{t.Fatal(e)}
 plain,e:=os.ReadFile(out);if e!=nil || string(plain)!="synthetic secret"{t.Fatal("round trip failed")}
 if _,e=Run(ctx,fixture{true},strings.TrimSpace(string(pub)),dest,"bad.age");e==nil{t.Fatal("expected failure")}
 if _,e=os.Stat(filepath.Join(dir,"bad.age"));!os.IsNotExist(e){t.Fatal("failed export uploaded")}
 if e=os.WriteFile(filepath.Join(dir,"good.age"),[]byte("corrupt"),0600);e!=nil{t.Fatal(e)}
 if e=Verify(ctx,m);e==nil{t.Fatal("corruption accepted")}
}
