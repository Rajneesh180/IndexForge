import React, {useEffect, useRef, useState} from 'react';
import {createRoot} from 'react-dom/client';
import './style.css';

type Stats={documents:number;repositories:string[];shards:number[];vocabulary:number;mode?:string;generation?:string;prepared_at?:string};
type Hit={repo:string;number:number;title:string;url:string;kind:string;state?:string;labels?:string[];updated_at?:string;created_at?:string;assignees?:string[];language?:string;snippet?:string;score:number};
type Shard={id:number;endpoint?:string;replica:boolean;error?:string;elapsed_ms:number};
type SearchResult={hits:Hit[];query:Record<string,string>;elapsed_ms:number;partial:boolean;shards?:Shard[];generation?:string};
type Filters={repo:string;state:string;kind:string;label:string;assignee:string;language:string};
type Tab='Search'|'Repositories'|'Cluster'|'Evidence';
const empty:Filters={repo:'',state:'',kind:'',label:'',assignee:'',language:''};
const tabs:Tab[]=['Search','Repositories','Cluster','Evidence'];
const examples=['Find good first issues in Kubernetes','memory leak','TLS certificate','unassigned good first issues across Go projects'];
const number=(n:number)=>n.toLocaleString();
const ms=(n:number)=>n.toFixed(2)+' ms';
function date(s?:string){if(!s||s.startsWith('0001-'))return 'Unknown';const d=new Date(s);return Number.isNaN(+d)?'Unknown':d.toLocaleDateString(undefined,{year:'numeric',month:'short',day:'numeric'});}
function safeLink(s:string){try{const u=new URL(s);return u.protocol==='https:'&&u.hostname==='github.com'?u.href:undefined}catch{return undefined}}
async function request<T>(path:string,signal?:AbortSignal):Promise<T>{const r=await fetch(path,{signal});if(!r.ok)throw Error('Request failed (HTTP '+r.status+')');return r.json() as Promise<T>}
function queryText(q:string,f:Filters){return [q.trim(),...Object.entries(f).filter(([,v])=>v.trim()).map(([k,v])=>k+':"'+v.replaceAll('"','').trim()+'"')].filter(Boolean).join(' ')}
function highlight(text:string,query:string){const terms=Array.from(new Set(query.toLowerCase().match(/[\p{L}\p{N}]+/gu)||[])).filter(t=>t.length>1).sort((a,b)=>b.length-a.length);if(!terms.length)return text;const pattern=new RegExp('('+terms.join('|')+')','giu');return text.split(pattern).map((s,i)=>terms.includes(s.toLowerCase())?<mark key={i}>{s}</mark>:s)}
function Field({label,children}:{label:string;children:React.ReactNode}){return <label className="field"><span>{label}</span>{children}</label>}
function Metric({label,value,detail}:{label:string;value:React.ReactNode;detail?:string}){return <div className="metric"><span>{label}</span><strong>{value}</strong>{detail&&<small>{detail}</small>}</div>}
function App(){
  const [tab,setTab]=useState<Tab>('Search');
  const [q,setQ]=useState(()=>new URLSearchParams(location.search).get('q')||'');
  const [filters,setFilters]=useState<Filters>(empty);
  const [stats,setStats]=useState<Stats>();
  const [statsError,setStatsError]=useState('');
  const [result,setResult]=useState<SearchResult>();
  const [loading,setLoading]=useState(false);
  const [error,setError]=useState('');
  const [theme,setTheme]=useState<'system'|'light'|'dark'>('system');
  const [repo,setRepo]=useState('');
  const [copyStatus,setCopyStatus]=useState('');
  const [repoFilter,setRepoFilter]=useState('');
  const pending=useRef<AbortController>();
  const generation=useRef(0);
  const input=useRef<HTMLInputElement>(null);
  function refresh(){setStatsError('');request<Stats>('/api/stats').then(setStats).catch(e=>setStatsError(e.message))}
  async function search(text=q,f=filters){
    const full=queryText(text,f);
    if(new TextEncoder().encode(full).length>512){setError('Search must be at most 512 bytes.');return}
    const id=++generation.current;pending.current?.abort();const controller=new AbortController();pending.current=controller;
    setError('');setLoading(true);setResult(undefined);
    const url=new URL(location.href);if(full)url.searchParams.set('q',full);else url.searchParams.delete('q');history.replaceState(null,'',url);
    try{const r=await request<SearchResult>('/api/search?limit=30&q='+encodeURIComponent(full),controller.signal);if(id===generation.current)setResult(r)}
    catch(e){if(id===generation.current&&!controller.signal.aborted)setError(e instanceof Error?e.message:'Search failed')}
    finally{if(id===generation.current)setLoading(false)}
  }
  useEffect(()=>{refresh();search(q,empty);return()=>pending.current?.abort()},[]);
  useEffect(()=>{document.documentElement.dataset.theme=theme},[theme]);
  useEffect(()=>{const handle=(e:KeyboardEvent)=>{if((e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==='k'){e.preventDefault();setTab('Search');setTimeout(()=>input.current?.focus(),0)}};window.addEventListener('keydown',handle);return()=>window.removeEventListener('keydown',handle)},[]);
  const set=(key:keyof Filters,value:string)=>setFilters(f=>({...f,[key]:value}));
  const parsed=result?.query||{};
  const words=parsed.Text||parsed.text||'';
  const ready=stats?.mode==='networked';
  const repos=stats?.repositories||[];
  const normalized=repo.trim().replace(/^https:\/\/github\.com\//i,'').replace(/\/$/,'');
  const valid=/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(normalized);
  const importCmd='go run ./cmd/indexforge import -repos '+normalized+' -pages 10 -data data/index.json';
  function chooseExample(s:string){setQ(s);setFilters(empty);setTab('Search');search(s,empty)}
  return <><a className="skip" href="#main">Skip to content</a><header><div className="nav"><a className="brand" href="/" aria-label="IndexForge home"><span className="logo" aria-hidden="true">IF</span>IndexForge</a><nav aria-label="Workspaces">{tabs.map(t=><button key={t} className={t===tab?'active':''} aria-current={t===tab?'page':undefined} onClick={()=>setTab(t)}>{t}</button>)}</nav><div className="navright"><select aria-label="Color theme" value={theme} onChange={e=>setTheme(e.target.value as typeof theme)}><option value="system">System</option><option value="light">Light</option><option value="dark">Dark</option></select><a href="https://github.com/Rajneesh180/IndexForge">GitHub ↗</a></div></div></header>
  <main id="main"><div className="eyebrow"><span className="dot" />{stats?ready?'NETWORKED SEARCH':'LOCAL SEARCH ENGINE':'CONNECTING'}<span className="muted"> / REAL GITHUB RECORDS</span></div>
  {statsError&&<div className="notice" role="alert">{statsError} <button onClick={refresh}>Retry connection</button></div>}
  {tab==='Search'&&<><section className="hero"><h1>Find the issue that matters.</h1><p>Explore open-source reports, contributions and pull requests across indexed repositories.</p><form className="searchbar" onSubmit={e=>{e.preventDefault();search()}}><span aria-hidden="true">⌕</span><input ref={input} aria-label="Search GitHub issues" value={q} onChange={e=>setQ(e.target.value)} placeholder="Find good first issues in Kubernetes" maxLength={512}/><kbd>Ctrl / ⌘ K</kbd><button className="primary">Search</button></form><div className="examples">{examples.map(s=><button key={s} onClick={()=>chooseExample(s)}>{s}</button>)}</div></section>
  <div className="workspace"><aside className="panel filters"><div className="paneltitle"><h2>Filters</h2><button className="textbutton" onClick={()=>{setFilters(empty);search(q,empty)}}>Clear</button></div>
  <Field label="Repository"><select value={filters.repo} onChange={e=>set('repo',e.target.value)}><option value="">All repositories</option>{repos.map(r=><option key={r}>{r}</option>)}</select></Field>
  <Field label="Status"><select value={filters.state} onChange={e=>set('state',e.target.value)}><option value="">Any status</option><option value="open">Open</option><option value="closed">Closed</option></select></Field>
  <Field label="Record type"><select value={filters.kind} onChange={e=>set('kind',e.target.value)}><option value="">Issues and pull requests</option><option value="issue">Issue</option><option value="pr">Pull request</option></select></Field>
  <Field label="Label"><input placeholder="e.g. good first issue" value={filters.label} onChange={e=>set('label',e.target.value)}/></Field>
  <Field label="Assignment"><select value={filters.assignee} onChange={e=>set('assignee',e.target.value)}><option value="">Any assignment</option><option value="none">Unassigned</option></select></Field>
  <Field label="Repository language"><input placeholder="e.g. Go" value={filters.language} onChange={e=>set('language',e.target.value)}/></Field>
  <button onClick={()=>search()}>Apply filters</button><small>Missing fields are unknown, never inferred.</small></aside>
  <section className="results" aria-label="Search results"><div className="resultshead"><div role="status" aria-live="polite">{loading?'Searching indexed shards…':result?<><b>{result.hits.length} results returned</b><span className="muted"> · {ms(result.elapsed_ms)} engine time</span></>:'Search results'}</div><button className="textbutton" onClick={()=>setTab('Cluster')}>Query trace ↗</button></div>
  {Object.entries(parsed).filter(([k,v])=>k.toLowerCase()!=='text'&&v).length>0&&<div className="tags parsed">{Object.entries(parsed).filter(([k,v])=>k.toLowerCase()!=='text'&&v).map(([k,v])=><span key={k} className="tag">{k}: {v}</span>)}</div>}
  {error&&<div className="notice" role="alert">{error} <button onClick={()=>search()}>Retry</button></div>}
  {result?.partial&&<div className="notice" role="alert">Partial results. One or more shards are unavailable; ranking covers responding shards only.</div>}
  {loading&&<div className="panel empty">Searching…</div>}
  {!loading&&result?.hits.length===0&&<div className="panel empty"><h2>No matching indexed records</h2><p>Try fewer terms or remove a filter. Results are limited to the imported corpus.</p></div>}
  {result?.hits.map(h=><article className="hit" key={h.repo+'#'+h.number}><div className="hitmeta">{h.repo} <span>#{h.number}</span><span className="score">BM25 {h.score.toFixed(3)}</span></div><h2><a href={safeLink(h.url)} target="_blank" rel="noopener noreferrer">{highlight(h.title,words)} <span className="arrow">↗</span></a></h2><div className="tags"><span className="tag">{h.kind==='pr'?'Pull request':'Issue'}</span><span className={'tag '+(h.state==='open'?'open':'')}>{h.state||'Unknown status'}</span>{(h.labels||[]).slice(0,8).map(l=><span className="tag" key={l}>{l}</span>)}</div><p className="snippet">{h.snippet?highlight(h.snippet,words):'Description is not included in this snapshot.'}</p><div className="hitmeta">Updated {date(h.updated_at)} <span>·</span> {Array.isArray(h.assignees)?h.assignees.length?'Assigned: '+h.assignees.join(', '):'Unassigned':'Assignment unknown'}</div></article>)}</section></div></>}
  {tab==='Repositories'&&<section><h1>Repository index</h1><p>Public GitHub records indexed in the current generation. Search coverage is limited to these repositories.</p><div className="metrics"><Metric label="Indexed records" value={stats?number(stats.documents):'—'}/><Metric label="Repositories" value={stats?repos.length:'—'}/><Metric label="Generation prepared" value={date(stats?.prepared_at)} detail="Not a live GitHub sync timestamp"/></div><div className="panel"><div className="paneltitle"><h2>Indexed repositories</h2><button onClick={refresh}>Refresh</button></div><input aria-label="Filter repositories" placeholder="Filter repositories" value={repoFilter} onChange={e=>setRepoFilter(e.target.value)}/>{repos.filter(r=>r.toLowerCase().includes(repoFilter.toLowerCase())).map(r=><div className="reporow" key={r}><a href={'https://github.com/'+r} target="_blank" rel="noopener noreferrer">{r} ↗</a><span className="tag">Indexed</span><button onClick={()=>chooseExample('repo:'+r)}>Search</button></div>)}</div><div className="panel"><h2>Import a public repository</h2><p>Import runs on the backend via the CLI. This public interface does not expose an unauthenticated ingestion endpoint or a GitHub token.</p><Field label="Repository URL or owner/name"><input value={repo} onChange={e=>{setRepo(e.target.value);setCopyStatus('')}} placeholder="https://github.com/owner/repo"/></Field>{valid&&<><pre>{importCmd}</pre><button onClick={async()=>{try{await navigator.clipboard.writeText(importCmd);setCopyStatus('Copied')}catch{setCopyStatus('Clipboard unavailable; select the command manually.')}}}>Copy import command</button> <span role="status">{copyStatus}</span></>}<p className="fine">A bounded API import creates a local snapshot. Refreshing this browser does not import new issues.</p></div></section>}
  {tab==='Cluster'&&<section><h1>Query execution</h1><p>Inspect the most recent actual search request, including replica routing and unavailable partitions.</p><div className="metrics"><Metric label="Execution mode" value={ready?'Networked':stats?'Local':'—'}/><Metric label="Partitions" value={stats?.shards.length??'—'}/><Metric label="Last query" value={result?ms(result.elapsed_ms):'—'}/></div><div className="panel"><div className="paneltitle"><h2>Shard topology</h2><button disabled={loading} onClick={()=>search()}>Run current query</button></div><div className="coordinator">Query coordinator</div><div className="shardgrid">{stats?.shards.map((count,id)=>{const s=result?.shards?.find(v=>v.id===id);return <div className="shard" key={id}><span className={'tag '+(s?.error?'bad':s?'open':'')}>{s?.error?'Unavailable':s?.replica?'Replica':s?'Primary':'Not measured'}</span><h2>Shard {id+1}</h2><p>{number(count)} records</p><b>{s?ms(s.elapsed_ms):'—'}</b>{s?.error&&<small>Request failed</small>}</div>})}</div><small>{ready?'Network timing reflects the last query, not a continuous health probe.':'Logical shards only; no independent-node measurements in local mode.'}</small></div><div className="panel"><h2>Generation identity</h2><pre>{stats?.generation||'Not available in local mode'}</pre><p>Immutable snapshot routing rejects mismatched generations. Partial responses are explicitly marked.</p></div></section>}
  {tab==='Evidence'&&<section><h1>Engineering evidence</h1><p>Reproducible tests and measured results, not simulated production metrics.</p><div className="metrics"><Metric label="Current corpus" value={stats?number(stats.documents):'—'} detail="Unique indexed records"/><Metric label="Vocabulary" value={stats?number(stats.vocabulary):'—'}/><Metric label="Last query latency" value={result?ms(result.elapsed_ms):'—'} detail="One query, not a percentile"/></div><div className="panel"><h2>Verification and benchmarks</h2><p>Verified CI run: December 4, 2026. Both engine versions searched the same 5,000 public GitHub records, with three trials of 120 sequential HTTP requests per version.</p><div className="metrics"><Metric label="Throughput improvement" value="14.64×" detail="26.69 → 390.68 queries/s"/><Metric label="Median trial p95" value="3.98 ms" detail="Original: 129.83 ms"/><Metric label="Ranking parity" value="12 / 12" detail="Single-node vs networked"/></div><p className="fine">Measured on independent processes within one CI runner, not live hosted latency. <a href="https://github.com/Rajneesh180/IndexForge/actions/runs/47326657237">Verified run ↗</a> · <a href="https://github.com/Rajneesh180/IndexForge/blob/main/docs/optimization-2026-12-04.md">Methodology ↗</a></p><div className="reporow"><a href="https://github.com/Rajneesh180/IndexForge/actions/workflows/ci.yml">Go verification and race tests ↗</a></div><div className="reporow"><a href="https://github.com/Rajneesh180/IndexForge/actions/workflows/real-corpus.yml">Real GitHub corpus benchmark ↗</a></div><div className="reporow"><a href="https://github.com/Rajneesh180/IndexForge">Source and reproduction instructions ↗</a></div></div><div className="panel"><h2>Measurement scope</h2><p>Queries run over a dated corpus, using custom BM25 ranking. Logical-shard tests and networked-process tests measure different things. A local multi-process test does not establish multi-host availability or production SLA.</p></div></section>}
  <footer><span>IndexForge / Custom Go search engine</span><span>{stats?number(stats.documents)+' indexed records':'Index unavailable'} · Snapshot search, not live GitHub coverage</span></footer></main></>
}
createRoot(document.getElementById('root')!).render(<App/>);
