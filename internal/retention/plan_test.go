package retention
import("testing";"time")
func TestPlan(t *testing.T){
 n:=time.Now()
 entries:=[]Entry{{"new",n,true},{"second",n.Add(-time.Hour),true},{"old",n.Add(-48*time.Hour),true},{"unknown",n.Add(-72*time.Hour),false}}
 p:=Plan(entries,n,24*time.Hour,2)
 if len(p)!=1 || p[0]!="old"{t.Fatal(p)}
 if p=Plan(entries,n,24*time.Hour,1);len(p)!=0{t.Fatal(p)}
}
