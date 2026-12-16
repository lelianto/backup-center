package worker
import("context";"net/http/httptest";"strings";"testing";"time")
func request(w *Worker,token,id string)*httptest.ResponseRecorder{
 r:=httptest.NewRequest("POST","/backup",nil)
 r.Header.Set("Authorization","Bearer "+token);r.Header.Set("Idempotency-Key",id)
 out:=httptest.NewRecorder();w.ServeHTTP(out,r);return out
}
func TestBusyAndRestart(t *testing.T){
 token:=strings.Repeat("x",32);dir:=t.TempDir()
 started:=make(chan struct{});release:=make(chan struct{});done:=make(chan int,1)
 w,e:=New(token,dir,func(context.Context,string,func()error)error{close(started);<-release;return nil});if e!=nil{t.Fatal(e)}
 go func(){done<-request(w,token,"first").Code}()
 select{case <-started:case <-time.After(5*time.Second):t.Fatal("worker did not start")}
 busy:=request(w,token,"second").Code
 close(release)
 if code:=<-done;code!=200{t.Fatal(code)}
 if busy!=503{t.Fatal(busy)}
 w2,e:=New(token,dir,func(context.Context,string,func()error)error{t.Fatal("duplicate execution after restart");return nil});if e!=nil{t.Fatal(e)}
 if code:=request(w2,token,"first").Code;code!=200{t.Fatal(code)}
}
