package retention
import (
 "sort"
 "time"
)
type Entry struct{Path string;Created time.Time;Verified bool}
// Plan returns candidates only. No deletion is performed.
// Keep at least minKeep verified backups, plus all recent or unverified entries.
func Plan(entries []Entry,now time.Time,maxAge time.Duration,minKeep int)[]string{
 if maxAge<=0 || minKeep<2{return nil}
 seen:=map[string]bool{}
 for _,e:=range entries{if e.Path=="" || seen[e.Path] || e.Created.IsZero() || e.Created.After(now){return nil};seen[e.Path]=true}
 items:=append([]Entry(nil),entries...)
 sort.Slice(items,func(i,j int)bool{return items[i].Created.After(items[j].Created)})
 var candidates []string
 verified:=0
 for _,e:=range items{
  if !e.Verified{continue}
  verified++
  if verified>minKeep && now.Sub(e.Created)>maxAge{candidates=append(candidates,e.Path)}
 }
 return candidates
}
