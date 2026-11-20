'use client'

import {useEffect, useMemo, useState} from 'react'

const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'

type CanonicalField = { canonical_name: string; category: string; document_types: string[]; aliases: string[] }
type BenchmarkSummary = {
    id: string;
    name: string;
    version: string;
    description: string;
    status: string;
    schema_version: string;
    pairing_version: string;
    reconciliation_version: string;
    case_count: number;
    scenario_count: number;
    latest_run_id?: string
}
type BenchmarkCase = {
    id: string;
    scenario_key: string;
    case_key: string;
    candidate_label: string;
    expected_is_same_episode: boolean;
    expected_pair_status: string;
    expected_overall_status: string;
    eob_fields: Record<string, string>;
    bill_fields: Record<string, string>;
    notes: string
}
type CaseResult = {
    case_id: string;
    scenario_key: string;
    case_key: string;
    candidate_label: string;
    expected_is_same_episode: boolean;
    expected_pair_status: string;
    actual_pair_status: string;
    expected_overall_status: string;
    actual_overall_status: string;
    episode_score: number;
    evidence_coverage: number;
    pair_correct: boolean;
    overall_correct: boolean;
    joint_correct: boolean
}
type Metrics = {
    case_count: number;
    scenario_count: number;
    pair_status_accuracy: number;
    overall_status_accuracy: number;
    joint_accuracy: number;
    positive_pair_recall: number;
    negative_rejection_rate: number;
    ranking_top1_accuracy: number;
    no_match_abstention_accuracy: number
}
type Run = {
    id: string;
    created_at: string;
    schema_version: string;
    pairing_version: string;
    reconciliation_version: string;
    metrics: Metrics;
    results: CaseResult[]
}
type BenchmarkDetail = BenchmarkSummary & { cases: BenchmarkCase[]; latest_run?: Run }

function pct(v: number | undefined) {
    return `${Math.round((v || 0) * 1000) / 10}%`
}

function badge(s: string) {
    return (s || '').replaceAll('_', ' ')
}

export default function ReconciliationBenchmarkPage() {
    const [schema, setSchema] = useState<{
        schema_version: string;
        pairing_version: string;
        reconciliation_version: string;
        fields: CanonicalField[]
    } | null>(null)
    const [benchmarks, setBenchmarks] = useState<BenchmarkSummary[]>([])
    const [selected, setSelected] = useState('')
    const [detail, setDetail] = useState<BenchmarkDetail | null>(null)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')

    async function loadBenchmarks() {
        setError('')
        try {
            const [sr, br] = await Promise.all([fetch(`${API}/reconciliation/schema`, {cache: 'no-store'}), fetch(`${API}/reconciliation-benchmarks`, {cache: 'no-store'})])
            const sj = await sr.json().catch(() => ({}));
            const bj = await br.json().catch(() => ({}))
            if (sr.ok) setSchema(sj); else setError(sj.error || 'Could not load canonical reconciliation schema.')
            if (br.ok) {
                const list = bj.benchmarks || [];
                setBenchmarks(list);
                if (!selected && list.length) setSelected(list[0].id)
            } else setError(bj.error || 'Could not load reconciliation benchmarks.')
        } catch {
            setError('Could not reach the API.')
        }
    }

    async function loadDetail(id: string) {
        if (!id) return
        try {
            const r = await fetch(`${API}/reconciliation-benchmarks/${id}`, {cache: 'no-store'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not load benchmark'));
                return
            }
            setDetail(j)
        } catch {
            setError('Could not reach the API while loading the benchmark.')
        }
    }

    useEffect(() => {
        loadBenchmarks()
    }, [])
    useEffect(() => {
        if (selected) loadDetail(selected)
    }, [selected])

    async function runBenchmark() {
        if (!selected) return
        setBusy(true);
        setError('')
        try {
            const r = await fetch(`${API}/reconciliation-benchmarks/${selected}/run`, {method: 'POST'});
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Benchmark run failed'))
            } else await loadDetail(selected)
        } catch {
            setError('Could not reach the API while running the benchmark.')
        } finally {
            setBusy(false)
        }
    }

    const scenarioCount = useMemo(() => new Set((detail?.cases || []).map(c => c.scenario_key)).size, [detail])
    const run = detail?.latest_run
    return <main className="shell">
        <div className="top">
            <div>
                <div className="eyebrow">Health Admin · Reconciliation research</div>
                <h1 className="title">Canonical Pairing Benchmark</h1>
                <div className="muted"><a className="link" href="/reconciliation">Reconciliation</a> · <a
                    className="link" href="/reconciliation/end-to-end">End-to-end benchmark</a> · <a className="link"
                                                                                                     href="/research">Research</a> · <a
                    className="link" href="/">Documents</a></div>
            </div>
        </div>
        <div className="warning"><b>Benchmark scope:</b> these controlled synthetic structured records isolate
            episode-pairing and reconciliation rules from upstream extraction error. Later frozen versions preserve
            prior results while testing rule refinements; v3 mirrors provider-ledger sign conventions seen in the
            paired-PDF extraction outputs. It is not evidence of end-to-end production accuracy.
        </div>
        {error && <div className="warning" style={{marginTop: 16}}>{error}</div>}

        <section className="card">
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Canonical layer</div>
                    <h2>Reconciliation schema</h2><p className="muted">Different annotation and model field names are
                    mapped into one document-independent vocabulary before pairing or financial comparison.</p></div>
                <span className="status">{schema?.schema_version || 'Loading…'}</span></div>
            {schema && <>
                <div className="muted" style={{marginBottom: 14}}>Pairing: {schema.pairing_version} ·
                    Rules: {schema.reconciliation_version}</div>
                <div className="reconGrid">{schema.fields.map(f => <div className="fieldCard"
                                                                        key={`${f.category}-${f.canonical_name}`}>
                    <div className="eyebrow">{f.category}</div>
                    <b>{f.canonical_name}</b>
                    <div className="muted" style={{fontSize: 12, marginTop: 6}}>{f.document_types.join(' + ')}</div>
                    <details style={{marginTop: 10}}>
                        <summary>{f.aliases.length} accepted field names</summary>
                        <div style={{fontSize: 12, lineHeight: 1.6, marginTop: 8}}>{f.aliases.join(' · ')}</div>
                    </details>
                </div>)}</div>
            </>}
        </section>

        <section className="card">
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Frozen logic benchmark</div>
                    <h2>{detail ? `${detail.name}-${detail.version}` : 'health-admin-reconciliation'}</h2><p
                    className="muted">True episode pairs, unrelated distractors, sparse-evidence candidates, near-date
                    pairs, and known financial mismatches.</p></div>
                {detail && <span className="status">{detail.status}</span>}</div>
            <div className="grid2" style={{alignItems: 'end'}}><label>Benchmark<select value={selected}
                                                                                       onChange={e => setSelected(e.target.value)}>{benchmarks.map(b =>
                <option key={b.id} value={b.id}>{b.name} · {b.version}</option>)}</select></label>
                <button className="button" disabled={busy || !selected}
                        onClick={runBenchmark}>{busy ? 'Running benchmark…' : 'Run frozen benchmark'}</button>
            </div>
            {detail &&
                <div style={{display: 'grid', gridTemplateColumns: 'repeat(4,minmax(0,1fr))', gap: 12, marginTop: 18}}>
                    <div className="fieldCard"><span className="muted">Cases</span>
                        <div style={{fontSize: 28, fontWeight: 750}}>{detail.cases.length}</div>
                    </div>
                    <div className="fieldCard"><span className="muted">Scenarios</span>
                        <div style={{fontSize: 28, fontWeight: 750}}>{scenarioCount}</div>
                    </div>
                    <div className="fieldCard"><span className="muted">Schema</span>
                        <div style={{fontSize: 13, fontWeight: 700, marginTop: 6}}>{detail.schema_version}</div>
                    </div>
                    <div className="fieldCard"><span className="muted">Benchmark state</span>
                        <div style={{fontSize: 18, fontWeight: 750, marginTop: 6}}>{detail.status}</div>
                    </div>
                </div>}
        </section>

        {run && <section className="card">
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Latest run</div>
                    <h2>Pairing & reconciliation metrics</h2>
                    <div className="muted">{new Date(run.created_at).toLocaleString()}</div>
                </div>
                <span className="status">{run.metrics.case_count} cases</span></div>
            <div style={{display: 'grid', gridTemplateColumns: 'repeat(4,minmax(0,1fr))', gap: 12}}>
                <div className="fieldCard"><span className="muted">Pair-status accuracy</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.pair_status_accuracy)}</div>
                </div>
                <div className="fieldCard"><span className="muted">Reconciliation accuracy</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.overall_status_accuracy)}</div>
                </div>
                <div className="fieldCard"><span className="muted">Joint accuracy</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.joint_accuracy)}</div>
                </div>
                <div className="fieldCard"><span className="muted">Top-1 true-pair ranking</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.ranking_top1_accuracy)}</div>
                </div>
                <div className="fieldCard"><span className="muted">Positive pair recall</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.positive_pair_recall)}</div>
                </div>
                <div className="fieldCard"><span className="muted">Negative rejection</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.negative_rejection_rate)}</div>
                </div>
                <div className="fieldCard"><span className="muted">No-match abstention</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{pct(run.metrics.no_match_abstention_accuracy)}</div>
                </div>
                <div className="fieldCard"><span className="muted">Scenarios</span>
                    <div style={{fontSize: 28, fontWeight: 750}}>{run.metrics.scenario_count}</div>
                </div>
            </div>
            <h3 style={{marginTop: 24}}>Case results</h3>
            <table className="table">
                <thead>
                <tr>
                    <th>Scenario / candidate</th>
                    <th>Expected pair</th>
                    <th>Actual pair</th>
                    <th>Score</th>
                    <th>Coverage</th>
                    <th>Expected outcome</th>
                    <th>Actual outcome</th>
                    <th>Result</th>
                </tr>
                </thead>
                <tbody>{run.results.map(r => <tr key={r.case_id}>
                    <td><b>{r.scenario_key}</b><br/><span className="muted">{r.candidate_label}</span></td>
                    <td>{badge(r.expected_pair_status)}</td>
                    <td>{badge(r.actual_pair_status)}</td>
                    <td>{r.episode_score.toFixed(1)}</td>
                    <td>{r.evidence_coverage.toFixed(0)}%</td>
                    <td>{badge(r.expected_overall_status)}</td>
                    <td>{badge(r.actual_overall_status)}</td>
                    <td><span
                        className={`reconBadge ${r.joint_correct ? 'ok' : 'bad'}`}>{r.joint_correct ? 'PASS' : 'FAIL'}</span>
                    </td>
                </tr>)}</tbody>
            </table>
        </section>}

        {detail &&
            <section className="card"><h2>Frozen benchmark cases</h2><p className="muted">Each benchmark version is
                immutable. Rule changes informed by failures are recorded as a new reconciliation version and evaluated
                against a new frozen benchmark version.</p>
                <div className="reconGrid">{detail.cases.map(c => <div className="fieldCard" key={c.id}>
                    <div className="sectionRow">
                        <div>
                            <div className="eyebrow">{c.scenario_key}</div>
                            <b>{c.candidate_label}</b></div>
                        <span
                            className={`reconBadge ${c.expected_is_same_episode ? 'ok' : 'warnBadge'}`}>{c.expected_is_same_episode ? 'TRUE PAIR' : 'DISTRACTOR'}</span>
                    </div>
                    <p className="muted" style={{fontSize: 12}}>{c.notes}</p>
                    <div style={{fontSize: 12}}><b>Expected pair:</b> {badge(c.expected_pair_status)}<br/><b>Expected
                        outcome:</b> {badge(c.expected_overall_status)}</div>
                    <details style={{marginTop: 10}}>
                        <summary>Canonical fields</summary>
                        <div style={{fontSize: 12, marginTop: 8, lineHeight: 1.6}}>
                            <b>EOB</b><br/>{Object.entries(c.eob_fields).map(([k, v]) => <div
                            key={`e-${k}`}>{k}: {v}</div>)}<br/><b>Medical
                            bill</b><br/>{Object.entries(c.bill_fields).map(([k, v]) => <div
                            key={`b-${k}`}>{k}: {v}</div>)}</div>
                    </details>
                </div>)}</div>
            </section>}
    </main>
}
