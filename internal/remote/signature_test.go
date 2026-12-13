package remote
import("testing";"bytes")
func TestManifestAuthentication(t *testing.T){
 k:=bytes.Repeat([]byte{42},32)
 m:=Manifest{Version:1,Path:"drive:one.age",Bytes:42}
 if e:=SignManifest(&m,k);e!=nil{t.Fatal(e)}
 if e:=AuthenticateManifest(m,k);e!=nil{t.Fatal(e)}
 m.Bytes++
 if e:=AuthenticateManifest(m,k);e==nil{t.Fatal("tampering accepted")}
}
