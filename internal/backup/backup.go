package backup

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "io"
 "os"
 "path/filepath"
)

type Source interface {
 Export(context.Context, io.Writer) error
}

type Result struct {
 Path string
 Bytes int64
 SHA256 string
}

// Run exports to a private temporary file and publishes without overwriting.
func Run(ctx context.Context, src Source, dest string) (Result, error) {
 if err := ctx.Err(); err != nil { return Result{}, err }
 if dest == "" { return Result{}, errors.New("destination required") }
 f, err := os.CreateTemp(filepath.Dir(dest), ".backup-*")
 if err != nil { return Result{}, err }
 defer os.Remove(f.Name())
 defer f.Close()
 h := sha256.New()
 if err := src.Export(ctx, io.MultiWriter(f,h)); err != nil { return Result{}, err }
 if err := ctx.Err(); err != nil { return Result{}, err }
 info, err := f.Stat()
 if err != nil { return Result{}, err }
 if info.Size() == 0 { return Result{}, errors.New("empty backup") }
 if err := f.Sync(); err != nil { return Result{}, err }
 if err := f.Close(); err != nil { return Result{}, err }
 if err := os.Link(f.Name(),dest); err != nil { return Result{}, err }
 return Result{dest,info.Size(),hex.EncodeToString(h.Sum(nil))},nil
}
