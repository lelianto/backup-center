package remote
import (
 "context"
 "io"
 "testing"
)
type neverSource struct{t *testing.T}
func(s neverSource)Export(context.Context,io.Writer)error{s.t.Fatal("source must not run");return nil}
func TestRejectInvalidConfig(t *testing.T){
 for _,c:=range [][3]string{{"","drive:backup","test.age"},{"age1test","/tmp","test.age"},{"age1test","drive:backup","test.dump"}}{
  if _,err:=Run(context.Background(),neverSource{t},c[0],c[1],c[2]);err==nil{t.Fatal("expected rejection")}
 }
}
