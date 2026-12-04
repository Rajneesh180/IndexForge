package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)
func TestCheckpointAdvance(t *testing.T) {
	now:=time.Date(2026,12,4,12,0,0,0,time.UTC)
	old:="2026-12-04T11:00:00Z"
	if got:=nextCheckpoint(old,false,now);got!=old {t.Fatal("capped update advanced",got)}
	for _,prev:=range []string{"",old} {
		if got:=nextCheckpoint(prev,true,now);got!="2026-12-04T11:58:00Z" {t.Fatal(got)}
	}
	if got:=nextCheckpoint("2026-12-04T12:30:00Z",true,now);got!="2026-12-04T12:30:00Z" {t.Fatal("clock rollback",got)}
}
func TestCheckpointManifestIntegrity(t *testing.T) {
	p:=filepath.Join(t.TempDir(),"manifest.json")
	if err:=writeManifest(p,[]byte(`{"snapshot_sha256":"abc","checkpoints":{"a/b":"2026-12-04T11:00:00Z"}}`));err!=nil {t.Fatal(err)}
	c,e:=loadCheckpoints(p,"abc")
	if e!=nil || c["a/b"]=="" {t.Fatal(c,e)}
	if _,e=loadCheckpoints(p,"def");e==nil {t.Fatal("accepted stale checkpoint")}
	if e=os.Remove(p);e!=nil {t.Fatal(e)}
	if c,e=loadCheckpoints(p,"abc");e!=nil || len(c)!=0 {t.Fatal(c,e)}
}
