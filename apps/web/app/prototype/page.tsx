'use client'

import {useEffect,useMemo,useState,useRef} from 'react'
import {ledgerDisplay} from './ledger-display'

const API=process.env.NEXT_PUBLIC_API_BASE_URL||'http://localhost:7001/api/v1'
type Benchmark={id:string;name:string;version:string;evaluation_role:string;latest_run_id?:string;latest_run_status?:string}
type Comparison={comparison_key:string;label:string;category:string;eob_value?:string;bill_value?:string;eob_evidence_text?:string;bill_evidence_text?:string;status:string;rationale:string}
type Scenario={scenario_key:string;expected_bill_document_key?:string;actual_top_bill_document_key?:string;actual_pair_status:string;actual_overall_status:string;episode_score:number;evidence_coverage:number;end_to_end_correct:boolean;comparisons:Comparison[]}
type Doc={document_key:string;filename:string;role:string;expected_document_type:string;predicted_document_type:string;classification_confidence?:number;classification_correct?:boolean;canonical_fields:Record<string,{Value?:string}>}
type Results={run_id:string;status:string;scenarios:Scenario[];documents:Doc[];metrics:Record<string,number>}
type Explanation={run_id:string;scenario_key:string;method:string;model:string;prompt_version:string;evaluation_mode:string;output:{headline:string;summary:string;key_points:{text:string;evidence_ids:string[]}[];next_steps:{text:string;action_id:string}[];caveat:string};metrics:{evidence_support_rate:number;required_fact_coverage:number;unsupported_claim_rate:number;numeric_grounding_rate:number;readability_grade:number}}
const moneyLabel=(status:string)=>status.replaceAll('_',' ').toLowerCase()
type Method='DETERMINISTIC_V1'|'GEMINI_GROUNDED_V1'
type ExplanationState={output?:Explanation;loading?:boolean;error?:string}
const explanationKey=(run:string,scenario:string,method:Method)=>JSON.stringify([run,scenario,method])
async function requestExplanation(run:string,scenario:string,method:Method):Promise<Explanation>{
 const r=await fetch(`${API}/reconciliation-e2e-runs/${encodeURIComponent(run)}/scenarios/${encodeURIComponent(scenario)}/plain-language-explanation`,{method:method==='GEMINI_GROUNDED_V1'?'POST':'GET',cache:'no-store'})
 const body=await r.json().catch(()=>null)
 if(!r.ok)throw new Error(body?.error||`Explanation request failed (HTTP ${r.status}).`)
 if(!body||body.run_id!==run||body.scenario_key!==scenario||body.method!==method||body.evaluation_mode!=='DEMO_ONLY'||!body.output||!body.metrics)throw new Error('Unexpected explanation response. Please rebuild the API and web services together.')
 return body
}

export default function PrototypePage(){
 const [results,setResults]=useState<Results|null>(null),[scenarioKey,setScenarioKey]=useState(''),[error,setError]=useState('')
 const [method,setMethod]=useState<Method>('DETERMINISTIC_V1'),[explanations,setExplanations]=useState<Record<string,ExplanationState>>({})
 const inFlight=useRef(new Set<string>()), completed=useRef(new Set<string>())
 const runID=results?.run_id||''
 const key=explanationKey(runID,scenarioKey,method)
 const deterministic=explanations[explanationKey(runID,scenarioKey,'DETERMINISTIC_V1')]
 const selected=explanations[key]
 const explanation=selected?.output
 async function loadExplanation(run:string,scenario:string,requested:Method){
  const k=explanationKey(run,scenario,requested)
  if(!run||!scenario||inFlight.current.has(k)||completed.current.has(k))return
  inFlight.current.add(k);setExplanations(old=>({...old,[k]:{loading:true}}))
  try{const output=await requestExplanation(run,scenario,requested);completed.current.add(k);setExplanations(old=>({...old,[k]:{output}}))}
  catch(e){setExplanations(old=>({...old,[k]:{error:e instanceof Error?e.message:'Could not load explanation.'}}))}
  finally{inFlight.current.delete(k)}
 }
 useEffect(()=>{(async()=>{try{const r=await fetch(`${API}/reconciliation-e2e-benchmarks`,{cache:'no-store'});const j=await r.json();const b=(j.benchmarks||[]).find((x:Benchmark)=>x.evaluation_role==='FINAL_TEST'&&x.latest_run_status==='COMPLETED')||(j.benchmarks||[]).find((x:Benchmark)=>x.latest_run_status==='COMPLETED');if(!b?.latest_run_id){setError('No completed integrated benchmark run is available yet.');return}const rr=await fetch(`${API}/reconciliation-e2e-runs/${b.latest_run_id}/results`,{cache:'no-store'});if(!rr.ok)throw new Error('Could not load integrated results.');const body=await rr.json();setResults(body);if(body.scenarios?.[0])setScenarioKey(body.scenarios[0].scenario_key)}catch(e){setError(e instanceof Error?e.message:'Could not reach the API.')}})()},[])
 useEffect(()=>{if(runID&&scenarioKey)void loadExplanation(runID,scenarioKey,'DETERMINISTIC_V1')},[runID,scenarioKey])
 const scenario=useMemo(()=>results?.scenarios.find(s=>s.scenario_key===scenarioKey),[results,scenarioKey])
 const eob=useMemo(()=>results?.documents.find(d=>d.document_key===`${scenarioKey}-EOB`),[results,scenarioKey])
 const bill=useMemo(()=>scenario?.actual_top_bill_document_key?results?.documents.find(d=>d.document_key===scenario.actual_top_bill_document_key):undefined,[results,scenario])
 return <main className="shell">
  <p><a className="link" href="/">← Documents</a> · <a className="link" href="/research/explanations">Explanation research</a> · <a className="link" href="/reconciliation/end-to-end">Research evidence</a></p>
  <div className="eyebrow">CSE 6950 · Integrated research prototype</div><h1>Patient-side administrative case explanation</h1>
  <div className="warning"><b>Research demonstration.</b> Uses synthetic benchmark documents and frozen research outputs. It does not provide medical, legal, coverage, or debt advice and is not a production healthcare workflow.</div>
  {error&&<div className="reconSummary badBox">{error}</div>}
  {!results?<section className="card">Loading completed end-to-end evidence…</section>:<>
   <section className="card"><div className="sectionRow"><div><h2>Choose a demonstrated case</h2><p className="muted">Each case below passed through the complete research chain: PDF → classification → structured extraction → episode association → reconciliation → grounded explanation.</p></div><label className="compactLabel">Case<select value={scenarioKey} onChange={e=>{setScenarioKey(e.target.value);setMethod('DETERMINISTIC_V1')}}>{results.scenarios.map(s=><option key={s.scenario_key}>{s.scenario_key}</option>)}</select></label></div><div className="prototypeSteps"><span>1 · PDF</span><span>2 · Classify</span><span>3 · Extract</span><span>4 · Associate</span><span>5 · Reconcile</span><span>6 · Explain</span></div></section>
   {scenario&&<>
    <section className="card patientHero"><div><div className="eyebrow">Case status</div><h2>{deterministic?.output?.output.headline||moneyLabel(scenario.actual_overall_status)}</h2><p>{deterministic?.output?.output.summary||'The case verdict is taken from the stored reconciliation result.'}</p></div><div className="patientStatus"><span className={scenario.actual_overall_status==='CONSISTENT'?'reconBadge ok':scenario.actual_overall_status==='MISMATCH'?'reconBadge bad':'reconBadge warnBadge'}>{scenario.actual_overall_status.replaceAll('_',' ')}</span><small>Episode score {scenario.episode_score.toFixed(1)} · evidence {scenario.evidence_coverage.toFixed(0)}%</small></div></section>
    <section className="card"><h2>1–3 · What the documents say</h2><div className="reconGrid">{[eob,bill].filter(Boolean).map(d=><div className="fieldCard" key={d!.document_key}><div className="sectionRow"><div><div className="eyebrow">{d!.role}</div><b>{d!.document_key}</b><div className="muted" style={{fontSize:12}}>{d!.filename}</div></div><span className="reconBadge ok">{d!.predicted_document_type}</span></div><div className="muted" style={{fontSize:12,marginTop:8}}>Classification {d!.classification_correct?'correct':'review'}{d!.classification_confidence!=null?` · ${(d!.classification_confidence!*100).toFixed(0)}% model-reported confidence`:''}</div><div style={{marginTop:10,fontSize:13,lineHeight:1.65}}>{Object.entries(d!.canonical_fields||{}).map(([k,v])=><div key={k}><b>{k.replaceAll('_',' ')}</b>: {v.Value||'—'}</div>)}</div></div>)}</div>{!bill&&<div className="reconSummary neutralBox">No matching bill was selected for this EOB. The workflow stops before financial reconciliation.</div>}</section>
    <section className="card"><h2>4–5 · Association and reconciliation evidence</h2><div className="layoutSummary"><span>Pair decision <b>{scenario.actual_pair_status.replaceAll('_',' ')}</b></span><span>Reconciliation <b>{scenario.actual_overall_status.replaceAll('_',' ')}</b></span><span>End-to-end <b>{scenario.end_to_end_correct?'PASS':'REVIEW'}</b></span></div><div className="reconGrid">{scenario.comparisons.map(c=>{
      const ledger=ledgerDisplay(c)
      return <div className="fieldCard" key={c.comparison_key}>
       <div className="sectionRow"><b>{ledger?.title||c.label}</b><span className={c.status==='MATCH'?'reconBadge ok':c.status==='MISMATCH'?'reconBadge bad':'reconBadge warnBadge'}>{c.status.replaceAll('_',' ')}</span></div>
       {ledger?<><div className="muted" style={{fontSize:12,marginTop:4}}>Internal financial verification</div><div className="comparePair"><div><span>{ledger.calculatedLabel}</span><b>{ledger.calculated}</b></div><div><span>{ledger.reportedLabel}</span><b>{ledger.reported}</b></div></div>{ledger.formula&&<p style={{fontSize:13,fontWeight:600,marginBottom:0}}>{ledger.formula}</p>}</>:<div className="comparePair"><div><span>EOB</span><b>{c.eob_value||'—'}</b></div><div><span>Bill</span><b>{c.bill_value||'—'}</b></div></div>}
       <p className="muted" style={{fontSize:12,marginBottom:0}}>{c.rationale}</p>
      </div>
    })}</div></section>
    <section className="card"><h2>6 · Plain-language explanation</h2>
    <p className="muted">Both methods use the same stored case evidence and verdict. Neither re-runs classification, extraction, pairing or reconciliation.</p>
    <div role="group" aria-label="Explanation method" className="prototypeMethodSwitch">
      <button type="button" aria-pressed={method==='DETERMINISTIC_V1'} onClick={()=>setMethod('DETERMINISTIC_V1')}>Deterministic <small>0 model calls</small></button>
      <button type="button" aria-pressed={method==='GEMINI_GROUNDED_V1'} onClick={()=>setMethod('GEMINI_GROUNDED_V1')}>Grounded Gemini <small>1 model request</small></button>
    </div>
    <p className="muted" style={{fontSize:13}}>{method==='DETERMINISTIC_V1'?'Generated by the Go evidence template.':'Gemini 3.5 Flash-Lite · selected explanation research method. Generation is on demand and demo-only.'}</p>
    {selected?.error&&<div role="alert" className="reconSummary badBox">{selected.error}</div>}
    {selected?.loading&&<p role="status" className="muted">{method==='GEMINI_GROUNDED_V1'?'Generating grounded Gemini explanation…':'Building deterministic explanation…'}</p>}
    {!explanation&&!selected?.loading&&(method==='GEMINI_GROUNDED_V1'||selected?.error)&&<button type="button" className="button" onClick={()=>void loadExplanation(runID,scenarioKey,method)}>{selected?.error?'Retry explanation':'Generate Gemini explanation'}</button>}
    {!explanation&&!selected?.loading&&!selected?.error&&method==='DETERMINISTIC_V1'&&<p className="muted">Loading deterministic explanation…</p>}
    {explanation&&<><div className={`reconSummary ${scenario.actual_overall_status==='CONSISTENT'?'okBox':scenario.actual_overall_status==='MISMATCH'?'badBox':'neutralBox'}`}><b>{explanation.output.headline}</b><br/>{explanation.output.summary}</div><p className="muted" style={{fontSize:12}}>Method: <b>{explanation.method}</b> · {explanation.model}{explanation.prompt_version?` · ${explanation.prompt_version}`:''} · Demo only (not a new final TEST)</p><h3>What supports this</h3><ul>{explanation.output.key_points.map((p,i)=><li key={i} style={{marginBottom:8}}>{p.text}<div className="muted" style={{fontSize:11,marginTop:3}}>Evidence: {p.evidence_ids.join(', ')}</div></li>)}</ul>{explanation.output.next_steps.length>0&&<><h3>Safe next step</h3><ul>{explanation.output.next_steps.map((a,i)=><li key={i}>{a.text}</li>)}</ul></>}<p className="muted" style={{fontSize:12}}>{explanation.output.caveat}</p><h3>Automated explanation checks</h3><p className="muted" style={{fontSize:12}}>Checks measure evidence references, required-fact coverage and exact numeric token grounding; they do not prove that every statement is factually correct. Demo metrics are separate from the locked research results.</p><div className="layoutSummary"><span>Evidence support <b>{(explanation.metrics.evidence_support_rate*100).toFixed(0)}%</b></span><span>Required fact coverage <b>{(explanation.metrics.required_fact_coverage*100).toFixed(0)}%</b></span><span>Unsupported claims <b>{(explanation.metrics.unsupported_claim_rate*100).toFixed(0)}%</b></span><span>Numeric grounding <b>{(explanation.metrics.numeric_grounding_rate*100).toFixed(0)}%</b></span><span>Reading grade <b>{explanation.metrics.readability_grade.toFixed(1)}</b></span></div></>}</section>
   </>}
  </>}
 </main>
}
