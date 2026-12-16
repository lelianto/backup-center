package remote

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "os"
 "os/exec"
 "strings"
 "time"
 "github.com/lelianto/dbraft/internal/backup"
)

type Manifest struct {
	Version    int
	Signature  string
	Path       string
	Bytes      int64
	SHA256     string
	VerifiedAt time.Time
	KeyID      string `json:",omitempty"`
}

func Verify(ctx context.Context, m Manifest) error {
	keys, e := loadManifestKeys()
	if e != nil {
		return e
	}
	if e = keys.authenticate(m); e != nil {
		return e
	}
	return verifyBytes(ctx, m)
}
func validArchiveManifest(m Manifest) bool {
	if !strings.HasSuffix(m.Path, ".age") ||
		!remotePattern.MatchString(strings.TrimSuffix(m.Path, ".age")) || m.Bytes <= 0 || len(m.SHA256) != 64 {
		return false
	}
	switch m.Version {
	case 1:
		return m.KeyID == ""
	case 2:
		return manifestKeyIDPattern.MatchString(m.KeyID)
	default:
		return false
	}
}

func verifyBytes(ctx context.Context,m Manifest) error {
 if !validArchiveManifest(m){return errors.New("invalid manifest")}
 cmd:=exec.CommandContext(ctx,"rclone","cat","--",m.Path)
 h:=sha256.New()
 count:=&counter{w:h}
 cmd.Stdout=count
 cmd.Stderr=io.Discard
 if err:=cmd.Run();err!=nil{return fmt.Errorf("remote read failed: %w",err)}
 if count.n!=m.Bytes || hex.EncodeToString(h.Sum(nil))!=m.SHA256{return errors.New("remote integrity mismatch")}
 return nil
}
type counter struct{w io.Writer;n int64}
func(c *counter)Write(p []byte)(int,error){n,e:=c.w.Write(p);c.n+=int64(n);return n,e}

func LoadManifest(path string)(Manifest,error){
 var m Manifest
 f,e:=os.Open(path);if e!=nil{return m,e};defer f.Close()
 d:=json.NewDecoder(io.LimitReader(f,65536));d.DisallowUnknownFields()
 if e=d.Decode(&m);e!=nil{return m,e}
 var extra any
 if e=d.Decode(&extra);e!=io.EOF{return m,errors.New("invalid trailing manifest data")}
 return m,nil
}

type decryptSource struct{m Manifest;identity string}
func(s decryptSource)Export(ctx context.Context,w io.Writer)error{
 fetch:=exec.CommandContext(ctx,"rclone","cat","--",s.m.Path)
 pipe,e:=fetch.StdoutPipe();if e!=nil{return e}
 h:=sha256.New();c:=&counter{w:h}
 decrypt:=exec.CommandContext(ctx,"age","--decrypt","--identity",s.identity)
 decrypt.Stdin=io.TeeReader(pipe,c);decrypt.Stdout=w
 if e=fetch.Start();e!=nil{return e}
 de:=decrypt.Run()
 if de!=nil{_ = fetch.Process.Kill()}
 fe:=fetch.Wait()
 if de!=nil{return errors.New("decryption failed")}
 if fe!=nil{return errors.New("download failed")}
 if c.n!=s.m.Bytes || hex.EncodeToString(h.Sum(nil))!=s.m.SHA256{return errors.New("download integrity mismatch")}
 return nil
}

// RestoreArchive recovers a local dump without touching any database.
func RestoreArchive(ctx context.Context,m Manifest,identity,dest string)(backup.Result,error){
 if identity=="" || dest==""{return backup.Result{},errors.New("identity and output required")}
 if err:=Verify(ctx,m);err!=nil{return backup.Result{},err}
 return backup.Run(ctx,decryptSource{m,identity},dest)
}
