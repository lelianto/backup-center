package worker

import(
 "context"
 "crypto/subtle"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "net/http"
 "os"
 "path/filepath"
 "regexp"
 "sync"
 "time"
)
type Record struct{
 ID string
 Status string
 Started time.Time
 Finished time.Time
}
type Worker struct{
 token string
 dir string
 run func(context.Context,string)error
 mu sync.Mutex
}
var idPattern=regexp.MustCompile("^[a-zA-Z0-9_-]{1,100}$")
func New(token,dir string,run func(context.Context,string)error)(*Worker,error){
 if len(token)<32 || dir=="" || run==nil{return nil,errors.New("token, state directory and runner required")}
 if e:=os.MkdirAll(dir,0700);e!=nil{return nil,e}
 return &Worker{token:token,dir:dir,run:run},nil
}
func(w *Worker)ServeHTTP(rw http.ResponseWriter,r *http.Request){
 if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")),[]byte("Bearer "+w.token))!=1{http.Error(rw,"unauthorized",401);return}
 if r.URL.Path!="/backup"{http.NotFound(rw,r);return}
 id:=r.Header.Get("Idempotency-Key")
 if delivery:=r.Header.Get("X-SendMQ-Delivery-Id");delivery!="" && r.Method==http.MethodPost{
 if len(delivery)>255 || id!=""{http.Error(rw,"ambiguous delivery identity",400);return}
 sum:=sha256.Sum256([]byte(delivery));id="smq-"+hex.EncodeToString(sum[:])
 }
 if !idPattern.MatchString(id){http.Error(rw,"invalid idempotency key",400);return}
 path:=filepath.Join(w.dir,id+".json")
 rw.Header().Set("Content-Type","application/json")
 if r.Method==http.MethodGet{
  b,e:=os.ReadFile(path);if e!=nil{http.Error(rw,"record unavailable",404);return};rw.Write(b);return
 }
 if r.Method!=http.MethodPost{http.Error(rw,"method not allowed",405);return}
 if !w.mu.TryLock(){rw.Header().Set("Retry-After","30");http.Error(rw,"worker busy",503);return}
 defer w.mu.Unlock()
 if b,e:=os.ReadFile(path);e==nil{
  var old Record
  if json.Unmarshal(b,&old)!=nil || old.Status!="succeeded"{http.Error(rw,"previous execution unresolved or failed; reconcile before new key",409);return}
  rw.Write(b);return
 }else if !os.IsNotExist(e){http.Error(rw,"state unavailable",500);return}
 rec:=Record{ID:id,Status:"running",Started:time.Now().UTC()}
 f,e:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
 if e!=nil{http.Error(rw,"cannot reserve execution",503);return}
 e=json.NewEncoder(f).Encode(rec)
 if e==nil{e=f.Sync()};ce:=f.Close()
 if e!=nil || ce!=nil{http.Error(rw,"state write failed",500);return}
 ctx,cancel:=context.WithTimeout(r.Context(),30*time.Minute);defer cancel()
 rec.Status="succeeded"
 if e=w.run(ctx,id);e!=nil{rec.Status="failed"}
 rec.Finished=time.Now().UTC()
 tmp,e:=os.CreateTemp(w.dir,".record-*")
 if e!=nil{http.Error(rw,"state write failed",500);return}
 defer os.Remove(tmp.Name())
 e=json.NewEncoder(tmp).Encode(rec);if e==nil{e=tmp.Sync()};ce=tmp.Close()
 if e!=nil || ce!=nil || os.Rename(tmp.Name(),path)!=nil{http.Error(rw,"state write failed",500);return}
 if rec.Status!="succeeded"{rw.WriteHeader(500)}
 json.NewEncoder(rw).Encode(rec)
}
