// Package remote implements encrypted-only remote backups.
package remote

import (
 "context"
 "errors"
 "fmt"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "strings"
 "time"
 "encoding/json"

 "github.com/lelianto/backup-center/internal/backup"
)

type encryptedSource struct {
 source backup.Source
 recipient string
}

func (s encryptedSource) Export(ctx context.Context,w io.Writer) error {
 cmd:=exec.CommandContext(ctx,"age","--encrypt","--recipient",s.recipient)
 cmd.Stdout=w
 cmd.Stderr=io.Discard
 pipe,err:=cmd.StdinPipe()
 if err!=nil{return err}
 if err=cmd.Start();err!=nil{return err}
 written:=&counter{w:pipe}
 exportErr:=s.source.Export(ctx,written)
 if exportErr==nil && written.n==0 {exportErr=errors.New("database export was empty")}
 closeErr:=pipe.Close()
 if exportErr!=nil || closeErr!=nil {_=cmd.Process.Kill()}
 waitErr:=cmd.Wait()
 if exportErr!=nil{return exportErr}
 if closeErr!=nil{return closeErr}
 if waitErr!=nil{return fmt.Errorf("encryption failed: %w",waitErr)}
 return ctx.Err()
}

var remotePattern=regexp.MustCompile("^[A-Za-z0-9_-]+:[A-Za-z0-9_/-]*$")
var namePattern=regexp.MustCompile("^[A-Za-z0-9_-]+[.]age$")
var recipientPattern=regexp.MustCompile("^age1[0-9a-z]+$")

// Run accepts a source, never a preexisting upload file. Only successful
// age output can reach rclone. Remote names must be unique per backup.
func Run(ctx context.Context,src backup.Source,recipient,destination,name string)(backup.Result,error){
 return RunWithUploadCheck(ctx,src,recipient,destination,name,nil)
}

// RunWithUploadCheck records the upload boundary before the first remote side effect.
func RunWithUploadCheck(ctx context.Context, src backup.Source, recipient, destination, name string, beforeUpload func() error) (backup.Result,error) {
 if !recipientPattern.MatchString(recipient){return backup.Result{},errors.New("native age public recipient required")}
 if !remotePattern.MatchString(destination) || !namePattern.MatchString(name){return backup.Result{},errors.New("invalid remote or backup name")}
 key,err:=manifestKey();if err!=nil{return backup.Result{},err}
 dir,err:=os.MkdirTemp("","backup-center-encrypted-*")
 if err!=nil{return backup.Result{},err}
 defer os.RemoveAll(dir)
 local:=filepath.Join(dir,name)
 result,err:=backup.Run(ctx,encryptedSource{src,recipient},local)
 if err!=nil{return backup.Result{},err}
 if beforeUpload!=nil {
  if err:=beforeUpload();err!=nil{return backup.Result{},err}
 }
 target:=backupPath(destination,name)
 cmd:=exec.CommandContext(ctx,"rclone","copyto","--immutable","--",local,target)
 cmd.Stderr=io.Discard
 if err=cmd.Run();err!=nil{return backup.Result{},fmt.Errorf("encrypted upload failed: %w",err)}
 result.Path=target
 m:=Manifest{Version:1,Path:target,Bytes:result.Bytes,SHA256:result.SHA256}
 if err:=verifyBytes(ctx,m);err!=nil{return backup.Result{},err}
 m.VerifiedAt=time.Now().UTC()
 if err:=SignManifest(&m,key);err!=nil{return backup.Result{},err}
 data,err:=json.Marshal(m);if err!=nil{return backup.Result{},err}
 manifest:=filepath.Join(dir,"manifest.json")
 if err=os.WriteFile(manifest,data,0600);err!=nil{return backup.Result{},err}
 // Metadata only: no database contents or credentials.
 cmd=exec.CommandContext(ctx,"rclone","copyto","--immutable","--",manifest,target+".json")
 if err=cmd.Run();err!=nil{return backup.Result{},fmt.Errorf("manifest upload failed: %w",err)}
 return result,nil
}

func backupPath(destination, name string) string {
	target := strings.TrimRight(destination, "/")
	if !strings.HasSuffix(target, ":") {
		target += "/"
	}
	return target + name
}
