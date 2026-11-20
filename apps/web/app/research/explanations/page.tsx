'use client'

import {useEffect, useMemo, useState} from 'react'

const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'
const pct = (n: number | undefined) => n == null ? '—' : `${(n * 100).toFixed(1)}%`

type Case = {
    id: string;
    case_key: string;
    split: string;
    scope: string;
    title: string;
    notes: string;
    context?: {
        document_type: string;
        status: string;
        facts: { id: string; label: string; value: string; source: string }[];
        actions: { id: string; text: string }[]
    };
    required_fact_ids?: string[]
}
type Attestation = {
    run_id: string;
    selected_method: string;
    validation_run_id: string;
    model_name: string;
    prompt_version: string;
    case_count: number;
    evidence_support_rate: number;
    required_fact_coverage: number;
    unsupported_claim_rate: number;
    numeric_grounding_rate: number;
    avg_readability_grade: number;
    human_review_count: number;
    human_avg_factual_correctness: number;
    human_avg_completeness: number;
    human_avg_readability: number;
    human_unsupported_claim_count: number;
    result_sha256: string;
    conclusion: string;
    locked_at: string;
    integrity_verified: boolean
}
type Benchmark = {
    id: string;
    name: string;
    version: string;
    description: string;
    status: string;
    model_name: string;
    prompt_version: string;
    validation_cases: Case[];
    test_case_count: number;
    test_sealed: boolean;
    test_cases?: Case[];
    selection?: { selected_method?: string; validation_run_id?: string; rationale?: string };
    final_test_run_id?: string;
    final_test_locked_at?: string;
    attestation?: Attestation
}
type Metrics = {
    evidence_support_rate: number;
    required_fact_coverage: number;
    unsupported_claim_rate: number;
    numeric_grounding_rate: number;
    avg_readability_grade: number
}
type RunSummary = {
    id: string;
    benchmark_id: string;
    method: string;
    evaluation_split: string;
    status: string;
    model_name: string;
    prompt_version: string;
    case_count: number;
    metrics?: Metrics;
    error?: string;
    created_at: string
}
type Result = {
    id: string;
    case_key: string;
    scope: string;
    title: string;
    output: {
        headline: string;
        summary: string;
        key_points: { text: string; evidence_ids: string[] }[];
        next_steps: { text: string; action_id: string }[];
        caveat: string
    };
    evidence_support_rate: number;
    required_fact_coverage: number;
    unsupported_claim_rate: number;
    numeric_grounding_rate: number;
    readability_grade: number;
    reviewed: boolean;
    human_factual_correctness?: number;
    human_completeness?: number;
    human_readability?: number;
    human_unsupported_claims?: boolean;
    review_notes?: string
}
type Run = RunSummary & { results?: Result[]; attested?: boolean; attestation?: Attestation }

type ReviewDraft = {
    factual_correctness: number;
    completeness: number;
    readability: number;
    unsupported_claims: boolean;
    notes: string
}

export default function ExplanationResearchPage() {
    const [bench, setBench] = useState<Benchmark | null>(null), [runs, setRuns] = useState<RunSummary[]>([]), [selectedRun, setSelectedRun] = useState<Run | null>(null), [busy, setBusy] = useState(''), [message, setMessage] = useState(''), [error, setError] = useState(''), [reviews, setReviews] = useState<Record<string, ReviewDraft>>({})
    const completedValidation = useMemo(() => runs.filter(r => r.evaluation_split === 'VALIDATION' && r.status === 'COMPLETED'), [runs])
    const active = runs.some(r => r.status === 'RUNNING')

    async function load() {
        try {
            const br = await fetch(`${API}/explanation-benchmarks`, {cache: 'no-store'});
            if (!br.ok) throw new Error('Could not load explanation benchmark.');
            const bj = await br.json();
            const first = bj.benchmarks?.[0];
            if (!first) return
            const [detailRes, runsRes] = await Promise.all([fetch(`${API}/explanation-benchmarks/${first.id}`, {cache: 'no-store'}), fetch(`${API}/explanation-runs?benchmark_id=${first.id}`, {cache: 'no-store'})])
            if (detailRes.ok) setBench(await detailRes.json());
            if (runsRes.ok) {
                const j = await runsRes.json();
                setRuns(j.runs || [])
            }
        } catch (e) {
            setError(e instanceof Error ? e.message : 'Could not reach the API.')
        }
    }

    useEffect(() => {
        load()
    }, [])
    useEffect(() => {
        if (!active) return;
        const t = setInterval(load, 2500);
        return () => clearInterval(t)
    }, [active])

    async function run(method: string, split = 'VALIDATION') {
        if (!bench) return;
        setBusy(`${method}:${split}`);
        setError('');
        setMessage('');
        const r = await fetch(`${API}/explanation-benchmarks/${bench.id}/run`, {
            method: 'POST',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({method, split})
        });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) {
            setError(j.error || 'Could not start explanation run.')
        } else {
            setMessage(split === 'TEST' ? 'Locked TEST started.' : 'Validation run started.');
            await load();
            if (j.run_id) setTimeout(() => viewRun(j.run_id), 800)
        }
        setBusy('')
    }

    async function viewRun(id: string) {
        const r = await fetch(`${API}/explanation-runs/${id}`, {cache: 'no-store'});
        if (!r.ok) return;
        const j = await r.json();
        setSelectedRun(j);
        const drafts: Record<string, ReviewDraft> = {};
        (j.results || []).forEach((x: Result) => {
            drafts[x.id] = {
                factual_correctness: x.human_factual_correctness || 5,
                completeness: x.human_completeness || 5,
                readability: x.human_readability || 5,
                unsupported_claims: x.human_unsupported_claims || false,
                notes: x.review_notes || ''
            }
        });
        setReviews(drafts)
    }

    async function saveReview(result: Result) {
        const d = reviews[result.id];
        if (!d) return;
        setBusy(`review:${result.id}`);
        const r = await fetch(`${API}/explanation-results/${result.id}/review`, {
            method: 'PUT',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify(d)
        });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) setError(j.error || 'Review could not be saved.'); else if (selectedRun) await viewRun(selectedRun.id);
        setBusy('')
    }

    async function selectMethod(run: RunSummary) {
        if (!bench) return;
        setBusy(`select:${run.id}`);
        const r = await fetch(`${API}/explanation-benchmarks/${bench.id}/select-method`, {
            method: 'POST',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({
                validation_run_id: run.id,
                rationale: 'Selected after automated grounding metrics and human review of factual correctness, completeness, readability, and unsupported output.'
            })
        });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) setError(j.error || 'Method could not be selected.'); else {
            setMessage(`${j.selected_method} selected. TEST is now unlocked.`);
            await load()
        }
        setBusy('')
    }

    return <main className="shell">
        <p><a className="link" href="/research">← Research</a> · <a className="link" href="/prototype">Integrated
            prototype</a></p>
        <div className="eyebrow">CSE 6950 · Plain-language explanation study</div>
        <h1>Grounded explanation evaluation</h1>
        <div className="warning"><b>Independent Study scope.</b> This evaluates consumer-understandable explanations
            over frozen structured evidence. It does not provide medical, legal, coverage, or debt advice.
        </div>
        {error && <div className="reconSummary badBox">{error}</div>}{message &&
        <div className="notice">{message}</div>}
        {!bench ? <section className="card">Loading explanation benchmark…</section> : <>
            <section className="card">
                <div className="sectionRow">
                    <div>
                        <div className="eyebrow">Frozen benchmark</div>
                        <h2 style={{marginBottom: 6}}>{bench.name} · {bench.version}</h2><p className="muted"
                                                                                            style={{maxWidth: 820}}>{bench.description}</p>
                    </div>
                    <span className="reconBadge ok">{bench.status}</span></div>
                <div className="metricGrid">
                    <div><span>Validation cases</span><b>{bench.validation_cases.length}</b></div>
                    <div><span>Locked TEST cases</span><b>{bench.test_case_count}</b></div>
                    <div><span>Methods</span><b>2</b></div>
                    <div><span>Selected method</span><b
                        style={{fontSize: 14}}>{bench.selection?.selected_method || 'Not selected'}</b></div>
                </div>
                <p className="muted">Model method: {bench.model_name} · Prompt: {bench.prompt_version}. TEST evidence
                    remains sealed until the selected method completes the one permitted TEST run.</p></section>
            {bench.attestation && <section className="card" style={{borderColor: '#9bd6ad', background: '#f6fff8'}}>
                <div className="sectionRow">
                    <div>
                        <div className="eyebrow">Independent Study explanation phase</div>
                        <h2 style={{marginBottom: 6}}>FINAL TEST LOCKED · immutable attestation</h2><p className="muted"
                                                                                                       style={{maxWidth: 860}}>The
                        selected method, automated TEST metrics, saved human reviews, and exact TEST outputs are
                        fingerprinted and frozen by the research workflow. The API blocks TEST reruns, review edits, and
                        method reselection after attestation; the fingerprint is reverified whenever the attestation is
                        loaded.</p></div>
                    <span className="reconBadge ok">{bench.attestation.conclusion}</span></div>
                <div className="metricGrid">
                    <div>
                        <span>TEST cases reviewed</span><b>{bench.attestation.human_review_count}/{bench.attestation.case_count}</b>
                    </div>
                    <div><span>Human factual</span><b>{bench.attestation.human_avg_factual_correctness.toFixed(2)}/5</b>
                    </div>
                    <div><span>Human completeness</span><b>{bench.attestation.human_avg_completeness.toFixed(2)}/5</b>
                    </div>
                    <div><span>Human readability</span><b>{bench.attestation.human_avg_readability.toFixed(2)}/5</b>
                    </div>
                </div>
                <div className="layoutSummary" style={{marginTop: 12}}>
                    <span>Support <b>{pct(bench.attestation.evidence_support_rate)}</b></span><span>Coverage <b>{pct(bench.attestation.required_fact_coverage)}</b></span><span>Unsupported <b>{pct(bench.attestation.unsupported_claim_rate)}</b></span><span>Numeric <b>{pct(bench.attestation.numeric_grounding_rate)}</b></span>
                </div>
                <p className="muted"
                   style={{fontSize: 12, marginTop: 12}}>Selected: {bench.attestation.selected_method} ·
                    Model: {bench.attestation.model_name} · Prompt: {bench.attestation.prompt_version}<br/>Result
                    fingerprint: <code>{bench.attestation.result_sha256}</code><br/>Integrity
                    check: <b>{bench.attestation.integrity_verified ? "VERIFIED" : "MISMATCH"}</b></p></section>}
            <section className="card"><h2>Method comparison on VALIDATION</h2><p className="muted">Run both methods
                against the same five frozen evidence cases. The deterministic method is the auditable baseline; Gemini
                receives only allowed evidence facts/actions and must cite fact IDs.</p>
                <div className="actionRow">
                    <button className="button" disabled={!!busy || active} onClick={() => run('DETERMINISTIC_V1')}>Run
                        deterministic baseline
                    </button>
                    <button className="button secondary" disabled={!!busy || active}
                            onClick={() => run('GEMINI_GROUNDED_V1')}>Run grounded Gemini
                    </button>
                </div>
            </section>
            <section className="card"><h2>Frozen VALIDATION cases</h2>
                <div className="reconGrid">{bench.validation_cases.map(c => <div className="fieldCard" key={c.id}>
                    <div className="eyebrow">{c.case_key} · {c.scope}</div>
                    <b>{c.title}</b><p className="muted" style={{fontSize: 12}}>{c.notes}</p>
                    <details>
                        <summary>Allowed evidence</summary>
                        <div style={{fontSize: 12, lineHeight: 1.6, marginTop: 8}}>{c.context?.facts.map(f => <div
                            key={f.id}><b>{f.label}</b>: {f.value} <span className="muted">({f.id})</span></div>)}</div>
                    </details>
                </div>)}</div>
            </section>
            <section className="card"><h2>Runs</h2>
                <table className="table">
                    <thead>
                    <tr>
                        <th>Method</th>
                        <th>Split</th>
                        <th>Status</th>
                        <th>Support</th>
                        <th>Coverage</th>
                        <th>Unsupported</th>
                        <th>Numeric</th>
                        <th>Reading grade</th>
                        <th></th>
                    </tr>
                    </thead>
                    <tbody>{runs.map(r => <tr key={r.id}>
                        <td><b>{r.method}</b></td>
                        <td>{r.evaluation_split}</td>
                        <td><span className="status">{r.status}</span>{r.error &&
                            <div className="muted" style={{fontSize: 11, marginTop: 4}}>{r.error}</div>}</td>
                        <td>{pct(r.metrics?.evidence_support_rate)}</td>
                        <td>{pct(r.metrics?.required_fact_coverage)}</td>
                        <td>{pct(r.metrics?.unsupported_claim_rate)}</td>
                        <td>{pct(r.metrics?.numeric_grounding_rate)}</td>
                        <td>{r.metrics?.avg_readability_grade?.toFixed(1) || '—'}</td>
                        <td>
                            <div className="actionRow">
                                <button className="smallButton secondary" disabled={r.status !== 'COMPLETED'}
                                        onClick={() => viewRun(r.id)}>Review
                                </button>
                                {r.evaluation_split === 'VALIDATION' && r.status === 'COMPLETED' &&
                                    <button className="smallButton" disabled={!!busy}
                                            onClick={() => selectMethod(r)}>Select</button>}</div>
                        </td>
                    </tr>)}{!runs.length && <tr>
                        <td colSpan={9} className="muted">No explanation runs yet.</td>
                    </tr>}</tbody>
                </table>
            </section>
            {bench.selection?.selected_method && <section className="card">
                <div className="sectionRow">
                    <div>
                        <div className="eyebrow">Method frozen for explanation TEST</div>
                        <h2>{bench.selection.selected_method}</h2><p className="muted">The three TEST cases remain
                        sealed. Run once using the selected method; after completion the TEST result and cases are
                        exposed and should not be used for post-TEST tuning.</p></div>
                    {bench.final_test_run_id ? <span className="reconBadge ok">TEST LOCKED</span> :
                        <button className="button" disabled={!!busy || active}
                                onClick={() => run(bench.selection!.selected_method!, 'TEST')}>Run final explanation
                            TEST once</button>}</div>
            </section>}
            {bench.test_cases && <section className="card"><h2>Final TEST cases · now unsealed</h2>
                <div className="reconGrid">{bench.test_cases.map(c => <div className="fieldCard" key={c.id}>
                    <div className="eyebrow">{c.case_key}</div>
                    <b>{c.title}</b><p className="muted" style={{fontSize: 12}}>{c.notes}</p></div>)}</div>
            </section>}
        </>}
        {selectedRun && <section className="card">
            <div className="sectionRow">
                <div><h2>{selectedRun.method} · {selectedRun.evaluation_split}</h2><p
                    className="muted">{selectedRun.attested ? 'This final TEST run and its saved human reviews are immutable under the research attestation.' : 'Human review rubric: 1=poor, 5=excellent. Mark unsupported claims if any explanation asserts a fact not supported by the supplied evidence.'}</p>
                </div>
                <div className="reconBadges"><span
                    className="status">{selectedRun.status}</span>{selectedRun.attested &&
                    <span className="reconBadge ok">ATTESTED</span>}</div>
            </div>
            {selectedRun.results?.map(res => {
                const d = reviews[res.id];
                return <div className="fieldCard" key={res.id} style={{marginTop: 14}}>
                    <div className="sectionRow">
                        <div>
                            <div className="eyebrow">{res.case_key} · {res.scope}</div>
                            <h3 style={{margin: '4px 0'}}>{res.output.headline}</h3></div>
                        <div className="reconBadges"><span
                            className="reconBadge ok">support {pct(res.evidence_support_rate)}</span><span
                            className="reconBadge ok">coverage {pct(res.required_fact_coverage)}</span><span
                            className={res.unsupported_claim_rate === 0 ? 'reconBadge ok' : 'reconBadge bad'}>unsupported {pct(res.unsupported_claim_rate)}</span>
                        </div>
                    </div>
                    <p>{res.output.summary}</p>
                    <ul>{res.output.key_points.map((p, i) => <li key={i}>{p.text} <span className="muted"
                                                                                        style={{fontSize: 11}}>({p.evidence_ids.join(', ')})</span>
                    </li>)}</ul>
                    {res.output.next_steps.length > 0 && <><b>Safe next steps</b>
                        <ul>{res.output.next_steps.map((a, i) => <li key={i}>{a.text}</li>)}</ul>
                    </>}<p className="muted" style={{fontSize: 12}}>{res.output.caveat}</p>
                    <div className="layoutSummary">
                        <span>Numeric grounding <b>{pct(res.numeric_grounding_rate)}</b></span><span>Reading grade <b>{res.readability_grade.toFixed(1)}</b></span>
                    </div>
                    {selectedRun.attested ? <div className="layoutSummary" style={{marginTop: 10}}>
                        <span>Human factual <b>{res.human_factual_correctness ?? '—'}/5</b></span><span>Completeness <b>{res.human_completeness ?? '—'}/5</b></span><span>Readability <b>{res.human_readability ?? '—'}/5</b></span><span>Unsupported claim <b>{res.human_unsupported_claims ? 'Yes' : 'No'}</b></span>
                    </div> : d && <div className="form">
                        <div className="two"><label>Factual correctness<select value={d.factual_correctness}
                                                                               onChange={e => setReviews(v => ({
                                                                                   ...v,
                                                                                   [res.id]: {
                                                                                       ...d,
                                                                                       factual_correctness: Number(e.target.value)
                                                                                   }
                                                                               }))}>{[1, 2, 3, 4, 5].map(n => <option
                            key={n}>{n}</option>)}</select></label><label>Completeness<select value={d.completeness}
                                                                                              onChange={e => setReviews(v => ({
                                                                                                  ...v,
                                                                                                  [res.id]: {
                                                                                                      ...d,
                                                                                                      completeness: Number(e.target.value)
                                                                                                  }
                                                                                              }))}>{[1, 2, 3, 4, 5].map(n =>
                            <option key={n}>{n}</option>)}</select></label></div>
                        <div className="two"><label>Readability<select value={d.readability}
                                                                       onChange={e => setReviews(v => ({
                                                                           ...v,
                                                                           [res.id]: {
                                                                               ...d,
                                                                               readability: Number(e.target.value)
                                                                           }
                                                                       }))}>{[1, 2, 3, 4, 5].map(n => <option
                            key={n}>{n}</option>)}</select></label><label>Unsupported factual claim?<select
                            value={d.unsupported_claims ? 'yes' : 'no'} onChange={e => setReviews(v => ({
                            ...v,
                            [res.id]: {...d, unsupported_claims: e.target.value === 'yes'}
                        }))}>
                            <option value="no">No</option>
                            <option value="yes">Yes</option>
                        </select></label></div>
                        <label>Review notes<textarea rows={2} value={d.notes} onChange={e => setReviews(v => ({
                            ...v,
                            [res.id]: {...d, notes: e.target.value}
                        }))}/></label>
                        <button className="smallButton" disabled={busy === `review:${res.id}`}
                                onClick={() => saveReview(res)}>{res.reviewed ? 'Update review' : 'Save review'}</button>
                    </div>}</div>
            })}</section>}
    </main>
}
