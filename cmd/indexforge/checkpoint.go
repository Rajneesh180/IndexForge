package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type importState struct {
	SnapshotSHA string            `json:"snapshot_sha256"`
	Checkpoints map[string]string `json:"checkpoints,omitempty"`
}

// Checkpoints must describe the exact snapshot being merged.
func loadCheckpoints(path, sha string) (map[string]string,error) {
	checkpoints := map[string]string{}
	b,err:=os.ReadFile(path)
	if os.IsNotExist(err) {return checkpoints,nil}
	if err!=nil {return nil,err}
	var s importState
	if err=json.Unmarshal(b,&s);err!=nil {return nil,err}
	if len(s.Checkpoints)==0 {return checkpoints,nil}
	if s.SnapshotSHA!=sha {return nil,fmt.Errorf("checkpoint snapshot mismatch; restore matching files or re-bootstrap with a normal import")}
	for repo,v:=range s.Checkpoints {
		if _,err=time.Parse(time.RFC3339,v);err!=nil {return nil,fmt.Errorf("invalid checkpoint for %s",repo)}
		checkpoints[repo]=v
	}
	return checkpoints,nil
}

// Bootstrap indexes a bounded historical window; subsequent capped updates
// cannot advance the checkpoint. Use request start time with an overlap.
func nextCheckpoint(previous string, complete bool, started time.Time) string {
	if previous!="" && !complete {return previous}
	next:=started.UTC().Add(-2*time.Minute)
	if previous!="" {
		if t,e:=time.Parse(time.RFC3339,previous);e==nil && t.After(next) {return previous}
	}
	return next.Format(time.RFC3339)
}

func writeManifest(path string,data []byte) error {
	f,e:=os.CreateTemp(filepath.Dir(path),".manifest-*")
	if e!=nil {return e}
	defer os.Remove(f.Name())
	defer f.Close()
	if _,e=f.Write(data);e!=nil {return e}
	if e=f.Sync();e!=nil {return e}
	if e=f.Close();e!=nil {return e}
	if e=os.Rename(f.Name(),path);e!=nil {return e}
	d,e:=os.Open(filepath.Dir(path))
	if e!=nil {return e}
	defer d.Close()
	return d.Sync()
}
