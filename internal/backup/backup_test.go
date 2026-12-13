package backup
import (
 "context"
 "errors"
 "io"
 "os"
 "path/filepath"
 "testing"
)
type sourceFunc func(context.Context,io.Writer) error
func (s sourceFunc) Export(c context.Context,w io.Writer) error{return s(c,w)}
func TestRun(t *testing.T){
 p:=filepath.Join(t.TempDir(),"backup")
 s:=sourceFunc(func(_ context.Context,w io.Writer)error{_,e:=io.WriteString(w,"abc");return e})
 r,e:=Run(context.Background(),s,p)
 if e!=nil{t.Fatal(e)}
 if r.Bytes!=3 || r.SHA256!="ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"{t.Fatal(r)}
 if _,e=Run(context.Background(),s,p);e==nil{t.Fatal("overwrite allowed")}
 b,e:=os.ReadFile(p);if e!=nil || string(b)!="abc"{t.Fatal("invalid output")}
}
func TestFailure(t *testing.T){
 dir:=t.TempDir();p:=filepath.Join(dir,"backup")
 s:=sourceFunc(func(_ context.Context,w io.Writer)error{io.WriteString(w,"partial");return errors.New("failed")})
 if _,e:=Run(context.Background(),s,p);e==nil{t.Fatal("expected failure")}
 entries,e:=os.ReadDir(dir);if e!=nil || len(entries)!=0{t.Fatal("partial files remain")}
}
