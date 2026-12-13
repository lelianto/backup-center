package postgres
import (
 "context"
 "io"
 "testing"
)
func TestMissingConfig(t *testing.T){
 t.Setenv("PGHOST","")
 if err:=(Source{}).Export(context.Background(),io.Discard);err==nil{t.Fatal("expected missing config error")}
}
func TestSupabaseTransactionPoolerRejected(t *testing.T){
 for _,key:=range []string{"PGHOST","PGUSER","PGDATABASE","PGPASSFILE","PGSSLROOTCERT"}{t.Setenv(key,"test")}
 t.Setenv("PGPASSWORD","")
 t.Setenv("PGSERVICE","")
 t.Setenv("PGPORT","6543")
 if err:=(Source{Supabase:true}).Export(context.Background(),io.Discard);err==nil{t.Fatal("expected port rejection")}
}
