'use client'

import {useEffect, useState} from 'react'

const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'

type BenchmarkSummary = {
    id: string;
    name: string;
    version: string;
    description: string;
    status: string;
    evaluation_role: string;
    run_limit?: number;
    method_freeze_key?: string;
    expectations_frozen_at?: string;
    model_name: string;
    classification_prompt_version: string;
    extraction_prompt_version: string;
    schema_version: string;
    pairing_version: string;
    reconciliation_version: string;
    document_count: number;
    scenario_count: number;
    latest_run_id?: string;
    latest_run_status?: string
}
type BenchmarkDoc = {
    id: string;
    document_key: string;
    episode_key?: string;
    role: string;
    filename: string;
    expected_document_type: string;
    expected_fields: Record<string, string | null>
}
type BenchmarkScenario = {
    scenario_key: string;
    eob_document_key: string;
    expected_bill_document_key?: string;
    expected_pair_status: string;
    expected_overall_status: string;
    notes: string
}
type BenchmarkDetail = BenchmarkSummary & { sealed: boolean; documents: BenchmarkDoc[]; scenarios: BenchmarkScenario[] }
type Job = {
    id: string;
    document_key: string;
    filename: string;
    status: string;
    stage: string;
    parser_source_type?: string;
    parser_page_count?: number;
    predicted_document_type?: string;
    classification_confidence?: number;
    classification_correct?: boolean;
    last_error?: string
}
type Progress = {
    run_id: string;
    benchmark_id: string;
    status: string;
    total_documents: number;
    completed_documents: number;
    current_document_key?: string;
    next_retry_at?: string;
    last_error?: string;
    jobs: Job[]
}
type Metrics = {
    classification_accuracy: number;
    extraction_presence_f1: number;
    extraction_normalized_value_accuracy: number;
    extraction_field_exact_accuracy: number;
    pairing_top1_accuracy: number;
    no_match_abstention_accuracy: number;
    reconciliation_accuracy: number;
    end_to_end_scenario_accuracy: number
}
type ScenarioResult = {
    scenario_key: string;
    expected_bill_document_key?: string;
    actual_top_bill_document_key?: string;
    expected_pair_status: string;
    actual_pair_status: string;
    expected_overall_status: string;
    actual_overall_status: string;
    episode_score: number;
    evidence_coverage: number;
    ranking_correct: boolean;
    pair_status_correct: boolean;
    reconciliation_correct: boolean;
    end_to_end_correct: boolean;
    comparisons: any[]
}
type DocumentResult = {
    document_key: string;
    filename: string;
    role: string;
    expected_document_type: string;
    parser_source_type?: string;
    parser_page_count?: number;
    parser_layout_version?: string;
    predicted_document_type: string;
    classification_confidence?: number;
    classification_correct?: boolean;
    predictions: any[];
    canonical_fields: Record<string, {
        Name?: string;
        Value?: string;
        RawValue?: string;
        PageNumber?: number;
        Evidence?: string
    }>
}
type FinalTestAttestation = {
    freeze_key: string;
    evaluation_mode: string;
    total_documents: number;
    scenario_count: number;
    scenario_pass_count: number;
    result_sha256: string;
    conclusion: string;
    locked_at: string
}
type Results = {
    run_id: string;
    benchmark_id: string;
    status: string;
    total_documents: number;
    completed_documents: number;
    metrics: Metrics;
    documents: DocumentResult[];
    scenarios: ScenarioResult[];
    started_at: string;
    completed_at: string;
    evaluation_mode?: string;
    source_run_id?: string;
    final_test_attestation?: FinalTestAttestation
}
type Freeze = {
    freeze_key: string;
    status: string;
    schema_version: string;
    pairing_version: string;
    reconciliation_version: string;
    model_name: string;
    classification_prompt_version: string;
    extraction_prompt_version: string;
    frozen_at: string;
    notes: string
}

function pct(v: number | undefined) {
    return `${Math.round((v || 0) * 1000) / 10}%`
}

function badge(v: string | undefined) {
    return (v || '').replaceAll('_', ' ')
}

function statusClass(ok: boolean) {
    return `reconBadge ${ok ? 'ok' : 'bad'}`
}

export default function EndToEndReconciliationPage() {
    const [benchmarks, setBenchmarks] = useState<BenchmarkSummary[]>([])
    const [selected, setSelected] = useState('')
    const [detail, setDetail] = useState<BenchmarkDetail | null>(null)
    const [runId, setRunId] = useState('')
    const [progress, setProgress] = useState<Progress | null>(null)
    const [results, setResults] = useState<Results | null>(null)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [freeze, setFreeze] = useState<Freeze | null>(null)

    async function loadFreeze() {
        try {
            const r = await fetch(`${API}/reconciliation/freeze`, {cache: 'no-store'});
            if (r.ok) setFreeze(await r.json())
        } catch {
        }
    }

    async function loadBenchmarks() {
        try {
            const r = await fetch(`${API}/reconciliation-e2e-benchmarks`, {cache: 'no-store'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not load end-to-end benchmarks.'));
                return
            }
            const list = j.benchmarks || [];
            setBenchmarks(list);
            if (!selected && list.length) {
                const preferred = list.find((b: BenchmarkSummary) => b.evaluation_role !== 'FINAL_TEST') || list[0];
                setSelected(preferred.id)
            }
        } catch {
            setError('Could not reach the API.')
        }
    }

    async function loadDetail(id: string) {
        if (!id) return
        try {
            const r = await fetch(`${API}/reconciliation-e2e-benchmarks/${id}`, {cache: 'no-store'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not load end-to-end benchmark.'));
                return
            }
            setDetail(j);
            if (j.latest_run_id) setRunId(j.latest_run_id)
        } catch {
            setError('Could not reach the API while loading benchmark details.')
        }
    }

    async function loadProgress(id: string) {
        if (!id) return
        try {
            const r = await fetch(`${API}/reconciliation-e2e-runs/${id}/progress`, {cache: 'no-store'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not load benchmark progress.'));
                return
            }
            setProgress(j)
            if (j.status === 'COMPLETED') {
                await loadResults(id);
                if (selected) await loadDetail(selected)
            }
        } catch {
            setError('Could not reach the API while loading benchmark progress.')
        }
    }

    async function loadResults(id: string) {
        try {
            const r = await fetch(`${API}/reconciliation-e2e-runs/${id}/results`, {cache: 'no-store'});
            const j = await r.json().catch(() => ({}))
            if (r.ok) setResults(j)
        } catch {
        }
    }

    async function runBenchmark() {
        if (!selected) return
        setBusy(true);
        setError('')
        try {
            const r = await fetch(`${API}/reconciliation-e2e-benchmarks/${selected}/run`, {method: 'POST'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                if (j.run_id) {
                    setRunId(j.run_id);
                    await loadProgress(j.run_id)
                }
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not start end-to-end benchmark.'))
                return
            }
            setRunId(j.run_id);
            setResults(null);
            await loadProgress(j.run_id);
            if (selected) await loadDetail(selected)
        } catch {
            setError('Could not reach the API while starting the benchmark.')
        } finally {
            setBusy(false)
        }
    }

    async function reuseUpstream() {
        if (!selected) return
        setBusy(true);
        setError('')
        try {
            const r = await fetch(`${API}/reconciliation-e2e-benchmarks/${selected}/reuse-upstream`, {method: 'POST'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                if (j.run_id) {
                    setRunId(j.run_id);
                    await loadProgress(j.run_id)
                }
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not reuse the completed upstream outputs.'))
                return
            }
            setRunId(j.run_id);
            setProgress(null);
            await loadResults(j.run_id)
        } catch {
            setError('Could not reach the API while re-evaluating stored outputs.')
        } finally {
            setBusy(false)
        }
    }

    useEffect(() => {
        loadBenchmarks();
        loadFreeze()
    }, [])
    useEffect(() => {
        if (selected) {
            setProgress(null);
            setResults(null);
            setRunId('');
            loadDetail(selected)
        }
    }, [selected])
    useEffect(() => {
        if (runId) loadProgress(runId)
    }, [runId])
    useEffect(() => {
        if (!runId || !progress || ['COMPLETED', 'FAILED'].includes(progress.status)) return
        const t = setInterval(() => loadProgress(runId), 3000);
        return () => clearInterval(t)
    }, [runId, progress?.status])

    const completed = progress?.status === 'COMPLETED' || !!results
    const finalTest = detail?.evaluation_role === 'FINAL_TEST'
    const finalTestAttempted = !!(finalTest && detail?.latest_run_id)
    const progressPct = progress && progress.total_documents ? Math.round(progress.completed_documents / progress.total_documents * 100) : 0

    return <main className="shell">
        <div className="top">
            <div>
                <div className="eyebrow">Health Admin · Reconciliation research</div>
                <h1 className="title">End-to-End Paired-PDF Benchmark</h1>
                <div className="muted"><a className="link" href="/reconciliation">Reconciliation</a> · <a
                    className="link" href="/reconciliation/benchmark">Canonical benchmark</a> · <a className="link"
                                                                                                   href="/research">Research</a>
                </div>
            </div>
        </div>
        <div className="warning">{finalTest ? <><b>Held-out final TEST:</b> this benchmark contains new frozen PDFs and
            scenarios that were not used to refine v4. Its fixtures and expected outcomes remain sealed until
            completion. The first run creates the single permitted TEST record; prior model outputs cannot be reused and
            no post-TEST tuning is allowed under v4.</> : <><b>Development benchmark:</b> frozen paired-PDF benchmarks
            localize failures across classification, extraction, episode ranking, and reconciliation. Later development
            versions may reuse compatible upstream outputs to isolate rule-only changes. No real PHI is
            present.</>}</div>
        {freeze && <div className="card" style={{marginTop: 16}}>
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Selected method freeze</div>
                    <b>{freeze.reconciliation_version}</b>
                    <div className="muted" style={{fontSize: 12, marginTop: 5}}>Schema: {freeze.schema_version} ·
                        Pairing: {freeze.pairing_version} · Model: {freeze.model_name}</div>
                </div>
                <span className="reconBadge ok">{badge(freeze.status)}</span></div>
            <p className="muted" style={{fontSize: 12, marginBottom: 0}}>{freeze.notes}</p></div>}
        {error && <div className="warning">{error}</div>}

        <section className="card">
            <div className="sectionRow">
                <div>
                    <div
                        className="eyebrow">{finalTest ? 'Locked held-out evaluation' : 'Frozen paired-PDF benchmark'}</div>
                    <h2>{detail ? `${detail.name}-${detail.version}` : 'health-admin-reconciliation'}</h2><p
                    className="muted">{detail?.description || 'Select a reconciliation benchmark.'}</p></div>
                {detail && <span
                    className={finalTest ? 'reconBadge warnBadge' : 'status'}>{finalTest ? 'FINAL TEST' : detail.status}</span>}
            </div>
            <div className="grid2" style={{alignItems: 'end'}}><label>Benchmark<select value={selected}
                                                                                       onChange={e => setSelected(e.target.value)}>{benchmarks.map(b =>
                <option key={b.id}
                        value={b.id}>{b.evaluation_role === 'FINAL_TEST' ? 'FINAL TEST · ' : ''}{b.name} · {b.version}</option>)}</select></label>
                <div style={{
                    display: 'flex',
                    gap: 8,
                    justifyContent: 'flex-end',
                    flexWrap: 'wrap'
                }}>{!finalTest && (detail?.version === 'v3' || detail?.version === 'v4') &&
                    <button className="smallButton" disabled={busy || !selected || completed}
                            onClick={reuseUpstream}>{busy ? 'Evaluating…' : 'Reuse compatible outputs · 0 model calls'}</button>}
                    <button className="button" disabled={busy || !selected || completed || finalTestAttempted}
                            onClick={runBenchmark}>{completed ? 'Final run complete' : finalTestAttempted ? 'Final TEST attempt locked' : busy ? 'Starting…' : finalTest ? 'Run locked final TEST once' : 'Run end-to-end benchmark'}</button>
                </div>
            </div>
            {detail && <div className="metricGrid">
                <div><span>PDF documents</span><b>{detail.document_count}</b></div>
                <div><span>Episode scenarios</span><b>{detail.scenario_count}</b></div>
                <div><span>Model</span><b style={{fontSize: 15}}>{detail.model_name}</b></div>
                <div><span>Expected model calls</span><b>{detail.document_count * 2}</b></div>
            </div>}
            {detail &&
                <div className="muted" style={{fontSize: 12}}>Classifier: {detail.classification_prompt_version} ·
                    Extractor: {detail.extraction_prompt_version}<br/>Schema: {detail.schema_version} ·
                    Pairing: {detail.pairing_version} · Reconciliation: {detail.reconciliation_version}</div>}
            {detail?.sealed &&
                <div className="warning" style={{marginTop: 14}}><b>Sealed before execution.</b> Fixture PDFs,
                    ground-truth fields, and expected scenario labels are intentionally hidden until this one-time TEST
                    completes. Freeze key: <b>{detail.method_freeze_key}</b>.</div>}
        </section>

        {progress && <section className="card">
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Run progress</div>
                    <h2>{badge(progress.status)}</h2>
                    <div className="muted">{progress.completed_documents}/{progress.total_documents} PDFs complete
                        · {progressPct}%
                    </div>
                </div>
                <span className="status">{progress.current_document_key || 'Finalizing'}</span></div>
            <div style={{
                height: 10,
                background: '#eaecf0',
                borderRadius: 999,
                overflow: 'hidden',
                margin: '14px 0 18px'
            }}>
                <div style={{height: '100%', width: `${progressPct}%`, background: '#101828'}}/>
            </div>
            {progress.next_retry_at && <div className="warning"><b>Paused safely.</b> Automatic resume
                after {new Date(progress.next_retry_at).toLocaleString()}. Completed PDFs will not be rerun.</div>}
            {progress.last_error &&
                <div className="muted" style={{fontSize: 12, marginBottom: 12}}>{progress.last_error}</div>}
            <table className="table">
                <thead>
                <tr>
                    <th>PDF</th>
                    <th>Stage</th>
                    <th>Status</th>
                    <th>Predicted type</th>
                    <th>Classification</th>
                </tr>
                </thead>
                <tbody>{progress.jobs.map(j => <tr key={j.id}>
                    <td><b>{j.document_key}</b><br/><span className="muted">{j.filename}</span></td>
                    <td>{badge(j.stage)}{j.parser_source_type && <><br/><span
                        className="muted">{j.parser_source_type}{j.parser_page_count ? ` · ${j.parser_page_count} page` : ''}</span></>}</td>
                    <td>{badge(j.status)}</td>
                    <td>{j.predicted_document_type || '—'}</td>
                    <td>{j.classification_correct === undefined ? '—' : <span
                        className={statusClass(!!j.classification_correct)}>{j.classification_correct ? 'CORRECT' : 'WRONG'}</span>}</td>
                </tr>)}</tbody>
            </table>
        </section>}

        {results?.final_test_attestation && <section className="card" style={{border: '2px solid #12b76a'}}>
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Research phase closure</div>
                    <h2>FINAL TEST LOCKED · Experimental phase complete</h2><p className="muted">The selected v4 method
                    and the single held-out final TEST result are now durably attested. This record is evidence, not a
                    tuning target; any later method change must use a new version.</p></div>
                <span className="reconBadge ok">LOCKED</span></div>
            <div className="metricGrid">
                <div><span>Final TEST PDFs</span><b>{results.final_test_attestation.total_documents}</b></div>
                <div>
                    <span>Scenarios passed</span><b>{results.final_test_attestation.scenario_pass_count}/{results.final_test_attestation.scenario_count}</b>
                </div>
                <div><span>Evaluation mode</span><b
                    style={{fontSize: 14}}>{badge(results.final_test_attestation.evaluation_mode)}</b></div>
                <div><span>Method freeze</span><b style={{fontSize: 13}}>{results.final_test_attestation.freeze_key}</b>
                </div>
            </div>
            <div className="muted" style={{fontSize: 12, marginTop: 12}}>Result
                fingerprint: <code>{results.final_test_attestation.result_sha256}</code><br/>Locked: {new Date(results.final_test_attestation.locked_at).toLocaleString()}
            </div>
        </section>}

        {results && <>
            <section className="card">
                <div className="sectionRow">
                    <div>
                        <div className="eyebrow">Locked end-to-end result</div>
                        <h2>Stage metrics</h2><p className="muted">A failure can now be localized to document
                        classification, structured extraction, episode ranking, or financial reconciliation.</p></div>
                    <span className="reconBadge ok">COMPLETED</span></div>
                {results.evaluation_mode && <div className="muted" style={{fontSize: 12, marginBottom: 12}}>Evaluation
                    mode: <b>{badge(results.evaluation_mode)}</b>{results.source_run_id && <> · upstream source
                        run <b>{results.source_run_id}</b></>}</div>}
                <div className="metricGrid">
                    <div><span>Classification accuracy</span><b>{pct(results.metrics.classification_accuracy)}</b></div>
                    <div><span>Extraction presence F1</span><b>{pct(results.metrics.extraction_presence_f1)}</b></div>
                    <div>
                        <span>Normalized value accuracy</span><b>{pct(results.metrics.extraction_normalized_value_accuracy)}</b>
                    </div>
                    <div>
                        <span>Extraction exact accuracy</span><b>{pct(results.metrics.extraction_field_exact_accuracy)}</b>
                    </div>
                    <div><span>Top-1 true-pair ranking</span><b>{pct(results.metrics.pairing_top1_accuracy)}</b></div>
                    <div><span>No-match abstention</span><b>{pct(results.metrics.no_match_abstention_accuracy)}</b>
                    </div>
                    <div><span>Reconciliation accuracy</span><b>{pct(results.metrics.reconciliation_accuracy)}</b></div>
                    <div>
                        <span>End-to-end scenario accuracy</span><b>{pct(results.metrics.end_to_end_scenario_accuracy)}</b>
                    </div>
                </div>
            </section>
            <section className="card"><h2>Episode outcomes</h2>
                <table className="table">
                    <thead>
                    <tr>
                        <th>Scenario</th>
                        <th>Expected bill</th>
                        <th>Top-ranked bill</th>
                        <th>Pair</th>
                        <th>Score / coverage</th>
                        <th>Expected</th>
                        <th>Actual</th>
                        <th>End-to-end</th>
                    </tr>
                    </thead>
                    <tbody>{results.scenarios.map(s => <tr key={s.scenario_key}>
                        <td><b>{s.scenario_key}</b></td>
                        <td>{s.expected_bill_document_key || 'NO MATCH'}</td>
                        <td>{s.actual_top_bill_document_key || '—'}</td>
                        <td>{badge(s.actual_pair_status)}</td>
                        <td>{s.episode_score.toFixed(1)} / {s.evidence_coverage.toFixed(0)}%</td>
                        <td>{badge(s.expected_overall_status)}</td>
                        <td>{badge(s.actual_overall_status)}</td>
                        <td><span
                            className={statusClass(s.end_to_end_correct)}>{s.end_to_end_correct ? 'PASS' : 'FAIL'}</span>
                        </td>
                    </tr>)}</tbody>
                </table>
                <div style={{marginTop: 16}}>{results.scenarios.map(s => <details key={`${s.scenario_key}-comparisons`}
                                                                                  style={{marginBottom: 10}}>
                    <summary><b>{s.scenario_key}</b> · reconciliation rule diagnostics</summary>
                    <div style={{overflowX: 'auto', marginTop: 8}}>
                        <table className="table">
                            <thead>
                            <tr>
                                <th>Rule</th>
                                <th>Category</th>
                                <th>EOB</th>
                                <th>Bill</th>
                                <th>Status</th>
                                <th>Rationale</th>
                            </tr>
                            </thead>
                            <tbody>{(s.comparisons || []).map((c: any) => <tr
                                key={`${s.scenario_key}-${c.comparison_key}`}>
                                <td><b>{c.label || c.comparison_key}</b></td>
                                <td>{c.category}</td>
                                <td>{c.eob_value || '—'}</td>
                                <td>{c.bill_value || '—'}</td>
                                <td><span
                                    className={c.status === 'MATCH' ? 'reconBadge ok' : c.status === 'MISMATCH' ? 'reconBadge bad' : 'status'}>{badge(c.status)}</span>
                                </td>
                                <td>{c.rationale}</td>
                            </tr>)}</tbody>
                        </table>
                    </div>
                </details>)}</div>
            </section>
            <section className="card"><h2>Document-understanding results</h2>
                <div className="reconGrid">{results.documents.map(d => <div className="fieldCard" key={d.document_key}>
                    <div className="sectionRow">
                        <div>
                            <div className="eyebrow">{d.role}</div>
                            <b>{d.document_key}</b>
                            <div className="muted" style={{fontSize: 12}}>{d.filename}</div>
                        </div>
                        <span className={statusClass(!!d.classification_correct)}>{d.predicted_document_type}</span>
                    </div>
                    <div style={{
                        fontSize: 12,
                        marginTop: 10
                    }}>Ingestion: <b>{d.parser_source_type || '—'}</b>{d.parser_page_count ? ` · ${d.parser_page_count} page` : ''}<br/>Expected
                        type: <b>{d.expected_document_type}</b>{d.classification_confidence !== undefined && <> ·
                            confidence {(d.classification_confidence * 100).toFixed(0)}%</>}</div>
                    <details style={{marginTop: 10}}>
                        <summary>Extracted canonical fields</summary>
                        <div style={{
                            fontSize: 12,
                            lineHeight: 1.6,
                            marginTop: 8
                        }}>{Object.entries(d.canonical_fields).length ? Object.entries(d.canonical_fields).map(([k, v]) =>
                                <div key={k}><b>{k}</b>: {(v as { Value?: string }).Value || '—'}</div>) :
                            <span className="muted">No canonical fields extracted.</span>}</div>
                    </details>
                </div>)}</div>
            </section>
        </>}

        {detail && (detail.sealed ? <section className="card">
            <div className="eyebrow">Held-out TEST material</div>
            <h2>Fixtures and expectations are sealed</h2><p className="muted">The TEST contract is already frozen in the
            database, but this page deliberately withholds the PDFs, expected extracted fields, correct pair labels, and
            expected reconciliation outcomes until the single final evaluation completes.</p>
            <div className="metricGrid">
                <div><span>Frozen PDFs</span><b>{detail.document_count}</b></div>
                <div><span>Frozen scenarios</span><b>{detail.scenario_count}</b></div>
                <div><span>Run limit</span><b>{detail.run_limit || 1}</b></div>
                <div><span>Reuse</span><b style={{fontSize: 15}}>PROHIBITED</b></div>
            </div>
        </section> : <>
            <section className="card"><h2>PDF fixtures</h2><p className="muted">These are actual synthetic PDFs, not
                pre-structured field records. Open any fixture to inspect what the model receives.</p>
                <div className="reconGrid">{detail.documents.map(d => <div className="fieldCard" key={d.document_key}>
                    <div className="sectionRow">
                        <div>
                            <div className="eyebrow">{d.role}</div>
                            <b>{d.document_key}</b>
                            <div className="muted" style={{fontSize: 12}}>{d.filename}</div>
                        </div>
                        <span className="status">{d.episode_key || 'DISTRACTOR'}</span></div>
                    <div style={{fontSize: 12, margin: '10px 0'}}>Expected
                        type: <b>{d.expected_document_type}</b> · {Object.keys(d.expected_fields || {}).length} scored
                        fields
                    </div>
                    <a className="smallButton" style={{display: 'inline-block', textDecoration: 'none'}} target="_blank"
                       rel="noreferrer"
                       href={`${API}/reconciliation-e2e-benchmarks/${detail.id}/documents/${d.document_key}/file`}>View
                        PDF</a></div>)}</div>
            </section>
            <section className="card"><h2>Frozen scenarios</h2>
                <div className="reconGrid">{detail.scenarios.map(s => <div className="fieldCard" key={s.scenario_key}>
                    <div className="eyebrow">{s.scenario_key}</div>
                    <b>{s.expected_bill_document_key ? 'True pair + distractors' : 'No-match scenario'}</b><p
                    className="muted" style={{fontSize: 12}}>{s.notes}</p>
                    <div style={{fontSize: 12}}>EOB: <b>{s.eob_document_key}</b><br/>Expected
                        bill: <b>{s.expected_bill_document_key || 'NONE'}</b><br/>Expected
                        pair: <b>{badge(s.expected_pair_status)}</b><br/>Expected
                        reconciliation: <b>{badge(s.expected_overall_status)}</b></div>
                </div>)}</div>
            </section>
        </>)}
    </main>
}
