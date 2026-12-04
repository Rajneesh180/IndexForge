"""Verify networked ranking and failover using real imported GitHub records."""
import json, math, pathlib, socket, subprocess, sys, tempfile, time
from urllib.request import urlopen
from urllib.parse import urlencode

exe = str(pathlib.Path(sys.argv[1]).resolve())
source = str(pathlib.Path(sys.argv[2]).resolve())
queries = ["TLS certificate", "memory leak", "runtime panic", "retry timeout", "cache performance", "good first issues in Kubernetes", "is:open repo:golang/go", "is:pr", "unassigned good first issues across Go projects", "scheduler", "connection reset", ""]
def get(url, path):
    with urlopen(url + path, timeout=10) as response:
        return json.load(response)
def search(url, q):
    return get(url, "/api/search?" + urlencode({"q": q, "limit": 10}))
def equal(a,b):
    assert not a["partial"] and not b["partial"], b.get("shards")
    assert len(a["hits"]) == len(b["hits"])
    for x,y in zip(a["hits"],b["hits"]):
        assert (x["repo"],x["number"]) == (y["repo"],y["number"])
        assert math.isclose(x["score"],y["score"],rel_tol=1e-12,abs_tol=1e-12)
def stop(p):
    if p.poll() is None:
        p.terminate()
        try: p.wait(timeout=5)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait(timeout=5)
def pct(samples,p):
    return sorted(samples)[math.ceil(len(samples)*p)-1]

with tempfile.TemporaryDirectory() as tmp:
    gen = tmp + "/generation"
    subprocess.run([exe,"prepare","-data",source,"-dir",gen,"-shards","3"],check=True)
    manifest=json.loads(pathlib.Path(gen,"manifest.json").read_text())
    assert sum(manifest["counts"]) >= 1000
    sockets=[socket.socket() for _ in range(6)]
    try:
        for s in sockets: s.bind(("127.0.0.1",0))
        ports=[str(s.getsockname()[1]) for s in sockets]
    finally:
        for s in sockets: s.close()
    urls=["http://127.0.0.1:"+p for p in ports]
    processes=[]
    def start(args,i,health):
        p=subprocess.Popen([exe,*args,"-addr","127.0.0.1:"+ports[i]],stdout=sys.stderr,stderr=sys.stderr)
        processes.append(p)
        for _ in range(300):
            if p.poll() is not None: raise RuntimeError("process exited: "+str(args))
            try:
                get(urls[i],health)
                return p
            except OSError: time.sleep(.1)
        raise RuntimeError("service did not become ready")
    def shard(i,j):
        return start(["shard","-dir",gen,"-id",str(i)],j,"/health")
    try:
        start(["serve","-data",source,"-shards","1"],0,"/api/stats")
        nodes=[shard(i,i+1) for i in range(3)]
        replica=shard(0,4)
        start(["coordinator","-dir",gen,"-routes",urls[1]+"|"+urls[4]+","+urls[2]+","+urls[3],"-timeout","2s"],5,"/api/stats")
        reference={q:search(urls[0],q) for q in queries}
        for q in queries: equal(reference[q],search(urls[5],q))
        trials=[]
        for _ in range(3):
            samples=[]
            for i in range(120):
                q=queries[i%len(queries)]
                t=time.perf_counter()
                result=search(urls[5],q)
                samples.append((time.perf_counter()-t)*1000)
                equal(reference[q],result)
            trials.append({"queries":len(samples),"p50_ms":pct(samples,.5),"p95_ms":pct(samples,.95),"p99_ms":pct(samples,.99),"sequential_http_queries_per_second":1000*len(samples)/sum(samples)})
        stop(nodes[0])
        for q in queries:
            got=search(urls[5],q)
            equal(reference[q],got)
            assert got["shards"][0]["replica"]
        stop(replica)
        got=search(urls[5],queries[0])
        assert got["partial"] and got["shards"][0]["error"]
        t=time.perf_counter()
        nodes[0]=shard(0,1)
        for q in queries: equal(reference[q],search(urls[5],q))
        print(json.dumps({"records":sum(manifest["counts"]),"shard_counts":manifest["counts"],"corpus_sha256":manifest["corpus_sha256"],"ranking_parity_queries":len(queries),"primary_failover":True,"double_failure_partial":True,"restart_recovery":True,"restart_and_parity_ms":(time.perf_counter()-t)*1000,"trials":trials,"scope":"Single CI runner, independent processes, sequential loopback HTTP; not multi-host or production SLA."},indent=2))
    finally:
        for p in reversed(processes): stop(p)
