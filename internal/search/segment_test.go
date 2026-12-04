package search

import (
	"encoding/json"
	"reflect"
	"testing"
)
func TestPersistentSegmentParity(t *testing.T) {
	// Unit fixtures only. The real-data workflow validates the same path on GitHub records.
	docs:=fixture()
	x,e:=Build(docs,3)
	if e!=nil {t.Fatal(e)}
	for i:=0;i<3;i++ {
		b,e:=x.MarshalSegment(i); if e!=nil {t.Fatal(e)}
		y,e:=LoadSegment(b); if e!=nil {t.Fatal(e)}
		for _,q:=range []string{"TLS","is:open","good first issues in kubernetes","missing",""} {
			p:=x.Normalize(Parse(q))
			want:=[]Hit{}
			for _,h:=range x.SearchGlobal(p,100,x.Corpus()) {
				if Partition(h.ID(),3)==i {want=append(want,h)}
			}
			got:=y.SearchGlobal(p,100,x.Corpus())
			if !reflect.DeepEqual(want,got) {t.Fatalf("shard %d query %q: mismatch",i,q)}
		}
	}
}
func TestRejectInvalidPosting(t *testing.T) {
	x,_:=Build(fixture(),1)
	b,_:=x.MarshalSegment(0)
	var s segment
	if e:=json.Unmarshal(b,&s);e!=nil {t.Fatal(e)}
	for _,post:=range s.Terms {post["not/a/real#999"]=1;break}
	b,_=json.Marshal(s)
	if _,e:=LoadSegment(b);e==nil {t.Fatal("accepted unknown posting reference")}
}
func TestEmptySegment(t *testing.T) {
	x,_:=Build(nil,1)
	b,_:=x.MarshalSegment(0)
	y,e:=LoadSegment(b)
	if e!=nil || y.Stats().Documents!=0 {t.Fatal("empty segment",e)}
}
