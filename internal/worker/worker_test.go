package worker
import("context";"net/http/httptest";"strings";"testing")
func TestIdempotency(t *testing.T){
 token:=strings.Repeat("a",32);calls:=0
 w,e:=New(token,t.TempDir(),func(context.Context,string,func()error)error{calls++;return nil});if e!=nil{t.Fatal(e)}
 for i:=0;i<2;i++{
  r:=httptest.NewRequest("POST","/backup",nil);r.Header.Set("Authorization","Bearer "+token);r.Header.Set("Idempotency-Key","job-1")
  out:=httptest.NewRecorder();w.ServeHTTP(out,r);if out.Code!=200{t.Fatal(out.Code,out.Body.String())}
 }
 if calls!=1{t.Fatal(calls)}
 r:=httptest.NewRequest("POST","/backup",nil);out:=httptest.NewRecorder();w.ServeHTTP(out,r);if out.Code!=401{t.Fatal(out.Code)}
}
