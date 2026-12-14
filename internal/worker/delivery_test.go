package worker
import("context";"net/http/httptest";"strings";"testing")
func TestSendMQDelivery(t *testing.T){
 token:=strings.Repeat("s",32);calls:=0
 w,e:=New(token,t.TempDir(),func(context.Context,string)error{calls++;return nil});if e!=nil{t.Fatal(e)}
 for _,id:=range []string{"delivery-1","delivery-1","delivery-2"}{
 r:=httptest.NewRequest("POST","/backup",nil);r.Header.Set("Authorization","Bearer "+token);r.Header.Set("X-SendMQ-Delivery-Id",id)
 out:=httptest.NewRecorder();w.ServeHTTP(out,r);if out.Code!=200{t.Fatal(out.Code)}
 }
 if calls!=2{t.Fatal(calls)}
}
