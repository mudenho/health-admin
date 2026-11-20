'use client'

import {FormEvent, useEffect, useMemo, useRef, useState} from 'react'

const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'

type Candidate = {
    id: string;
    filename: string;
    document_type: 'EOB' | 'MEDICAL_BILL';
    review_status: string;
    model_output_available: boolean
}
type Comparison = {
    comparison_key: string;
    label: string;
    category: string;
    eob_field_name?: string;
    bill_field_name?: string;
    eob_value?: string;
    bill_value?: string;
    eob_page_number?: number;
    bill_page_number?: number;
    eob_evidence_text?: string;
    bill_evidence_text?: string;
    status: 'MATCH' | 'MISMATCH' | 'INSUFFICIENT_INFORMATION' | 'NOT_APPLICABLE';
    difference_amount?: number;
    rationale: string
}
type Reconciliation = {
    id: string;
    pair_status: string;
    episode_score?: number;
    evidence_coverage?: number;
    pairing_version?: string;
    overall_status: string;
    summary: string;
    source_mode: string;
    eob: { id: string; filename: string };
    medical_bill: { id: string; filename: string };
    comparisons: Comparison[];
    created_at?: string
}
type History = {
    id: string;
    source_mode: string;
    pair_status: string;
    episode_score?: number;
    evidence_coverage?: number;
    pairing_version?: string;
    overall_status: string;
    summary: string;
    created_at: string;
    eob_filename: string;
    bill_filename: string
}
type PairComponent = {
    key: string;
    label: string;
    weight: number;
    observed: boolean;
    similarity?: number;
    eob_value?: string;
    bill_value?: string;
    rationale: string
}
type PairCandidate = {
    eob_document_id: string;
    bill_document_id: string;
    bill_filename: string;
    score: number;
    coverage: number;
    pair_status: string;
    components: PairComponent[]
}

const badge = (s: string) => s.replaceAll('_', ' ')

export default function ReconciliationPage() {
    const [candidates, setCandidates] = useState<Candidate[]>([])
    const [history, setHistory] = useState<History[]>([])
    const [eob, setEob] = useState('')
    const [bill, setBill] = useState('')
    const [sourceMode, setSourceMode] = useState<'GROUND_TRUTH' | 'MODEL_OUTPUT'>('GROUND_TRUTH')
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [result, setResult] = useState<Reconciliation | null>(null)
    const [selectedRunId, setSelectedRunId] = useState('')
    const [pairCandidates, setPairCandidates] = useState<PairCandidate[]>([])
    const [pairBusy, setPairBusy] = useState(false)
    const [pairError, setPairError] = useState('')
    const resultRef = useRef<HTMLElement | null>(null)
    const runRef = useRef<HTMLElement | null>(null)
    const eobs = useMemo(() => candidates.filter(x => x.document_type === 'EOB'), [candidates])
    const bills = useMemo(() => candidates.filter(x => x.document_type === 'MEDICAL_BILL'), [candidates])

    async function load() {
        try {
            const [c, h] = await Promise.all([fetch(`${API}/reconciliation/candidates`, {cache: 'no-store'}), fetch(`${API}/reconciliations`, {cache: 'no-store'})])
            const cj = await c.json();
            const hj = await h.json()
            if (c.ok) {
                setCandidates(cj.documents || [])
            }
            if (h.ok) {
                setHistory(hj.reconciliations || [])
            }
        } catch {
            setError('Could not reach the API.')
        }
    }

    useEffect(() => {
        load()
    }, [])
    useEffect(() => {
        if (!eob && eobs.length) setEob(eobs[0].id)
    }, [eobs, eob])
    useEffect(() => {
        if (!bill && bills.length) setBill(bills[0].id)
    }, [bills, bill])
    useEffect(() => {
        if (!eob) {
            setPairCandidates([]);
            return
        }
        let cancelled = false
        ;(async () => {
            setPairBusy(true);
            setPairError('')
            try {
                const r = await fetch(`${API}/reconciliation/pair-candidates?eob_document_id=${encodeURIComponent(eob)}&source_mode=${encodeURIComponent(sourceMode)}`, {cache: 'no-store'})
                const j = await r.json().catch(() => ({}))
                if (cancelled) return
                if (!r.ok) {
                    setPairCandidates([]);
                    setPairError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not rank candidate bills'))
                } else {
                    setPairCandidates(j.candidates || [])
                }
            } catch {
                if (!cancelled) {
                    setPairCandidates([]);
                    setPairError('Could not reach the API while ranking candidate bills.')
                }
            } finally {
                if (!cancelled) setPairBusy(false)
            }
        })()
        return () => {
            cancelled = true
        }
    }, [eob, sourceMode])
    useEffect(() => {
        if (result) {
            requestAnimationFrame(() => resultRef.current?.scrollIntoView({behavior: 'smooth', block: 'start'}))
        }
    }, [result])

    async function run(e: FormEvent) {
        e.preventDefault();
        setBusy(true);
        setError('');
        setResult(null)
        const r = await fetch(`${API}/reconciliations`, {
            method: 'POST',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({eob_document_id: eob, bill_document_id: bill, source_mode: sourceMode})
        })
        const j = await r.json().catch(() => ({}))
        if (!r.ok) {
            setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Reconciliation failed'))
        } else {
            setSelectedRunId(j.id || '');
            setResult(j);
            await load()
        }
        setBusy(false)
    }

    async function openRun(id: string) {
        setError('')
        try {
            const r = await fetch(`${API}/reconciliations/${id}`, {cache: 'no-store'})
            const j = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(j.detail ? `${j.error}: ${j.detail}` : (j.error || 'Could not load reconciliation'))
                return
            }
            setSelectedRunId(id)
            setResult(j)
        } catch {
            setError('Could not reach the API while loading the reconciliation.')
        }
    }

    return <main className="shell">
        <div className="top">
            <div>
                <div className="eyebrow">Health Admin · Reconciliation</div>
                <h1 className="title">EOB ↔ Medical Bill</h1>
                <div className="muted"><a className="link" href="/">Documents</a> · <a className="link"
                                                                                       href="/research">Research</a> · <a
                    className="link" href="/reconciliation/benchmark">Pairing benchmark</a> · <a className="link"
                                                                                                 href="/reconciliation/end-to-end">End-to-end
                    benchmark</a></div>
            </div>
        </div>
        <div className="warning"><b>Administrative consistency only.</b> This prototype compares document evidence; it
            does not make coverage, legal, or payment determinations.
        </div>
        <section className="card">
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">Episode association</div>
                    <h2>Candidate medical bills</h2><p className="muted">Bills are ranked automatically for the selected
                    EOB using provider similarity, service-date proximity, patient/member identity where available, and
                    billed/charge amounts. Missing evidence reduces coverage instead of counting as a mismatch.</p>
                </div>
                <div
                    className="status">{pairBusy ? 'Ranking…' : `${pairCandidates.length} candidate${pairCandidates.length === 1 ? '' : 's'}`}</div>
            </div>
            <div className="grid2" style={{marginBottom: 18}}>
                <label>EOB to match<select value={eob} onChange={e => setEob(e.target.value)}>{eobs.map(x => <option
                    key={x.id}
                    value={x.id}>{x.filename}{x.model_output_available ? ' · model ready' : ''}</option>)}</select></label>
                <label>Pairing evidence source<select value={sourceMode}
                                                      onChange={e => setSourceMode(e.target.value as any)}>
                    <option value="GROUND_TRUTH">Ground truth — validate pairing logic</option>
                    <option value="MODEL_OUTPUT">EXP-006B model output — end-to-end behavior</option>
                </select></label>
            </div>
            {pairError && <div className="warning" style={{marginBottom: 16}}>{pairError}</div>}
            {!pairBusy && !pairError && pairCandidates.length === 0 &&
                <div className="muted">No comparable medical-bill candidates are available for this source mode.</div>}
            <div className="reconGrid">{pairCandidates.slice(0, 8).map((c, i) => <div className="fieldCard"
                                                                                      key={c.bill_document_id}>
                <div className="sectionRow">
                    <div>
                        <div className="eyebrow">Rank #{i + 1}</div>
                        <b>{c.bill_filename}</b></div>
                    <span
                        className={`reconBadge ${c.pair_status === 'LIKELY_SAME_EPISODE' ? 'ok' : c.pair_status === 'UNLIKELY_MATCH' ? 'bad' : 'warnBadge'}`}>{badge(c.pair_status)}</span>
                </div>
                <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, margin: '12px 0'}}>
                    <div><span className="muted" style={{fontSize: 12}}>Episode score</span>
                        <div style={{fontSize: 26, fontWeight: 750}}>{c.score.toFixed(1)}<span
                            style={{fontSize: 13, fontWeight: 500}}>/100</span></div>
                    </div>
                    <div><span className="muted" style={{fontSize: 12}}>Evidence coverage</span>
                        <div style={{fontSize: 26, fontWeight: 750}}>{c.coverage.toFixed(0)}%</div>
                    </div>
                </div>
                <details>
                    <summary>Why this rank?</summary>
                    {c.components.map(x => <div key={x.key}
                                                style={{padding: '8px 0', borderBottom: '1px solid #edf0f4'}}>
                        <div style={{display: 'flex', justifyContent: 'space-between', gap: 12}}>
                            <b>{x.label}</b><span>{x.observed ? `${Math.round((x.similarity || 0) * 100)}%` : 'not observed'}</span>
                        </div>
                        <div className="muted" style={{fontSize: 12, marginTop: 3}}>{x.rationale}</div>
                        {x.observed && <div style={{fontSize: 12, marginTop: 4}}>EOB: {x.eob_value || '—'} ·
                            Bill: {x.bill_value || '—'}</div>}</div>)}</details>
                <button className="smallButton" style={{marginTop: 12}} onClick={() => {
                    setBill(c.bill_document_id);
                    requestAnimationFrame(() => runRef.current?.scrollIntoView({behavior: 'smooth', block: 'start'}))
                }}>Use this pair
                </button>
            </div>)}</div>
        </section>
        <section className="card" ref={runRef}>
            <div className="sectionRow">
                <div><h2>Run reconciliation</h2><p className="muted">Choose an EOB and a provider bill. Ground-truth
                    mode validates the rules independently; model-output mode evaluates the end-to-end pipeline where
                    EXP-006B predictions exist.</p></div>
            </div>
            <form className="form" onSubmit={run}>
                <div className="grid2">
                    <label>EOB<select value={eob} onChange={e => setEob(e.target.value)}>{eobs.map(x => <option
                        key={x.id}
                        value={x.id}>{x.filename}{x.model_output_available ? ' · model ready' : ''}</option>)}</select></label>
                    <label>Medical bill<select value={bill} onChange={e => setBill(e.target.value)}>{bills.map(x =>
                        <option key={x.id}
                                value={x.id}>{x.filename}{x.model_output_available ? ' · model ready' : ''}</option>)}</select></label>
                </div>
                <label>Structured-field source<select value={sourceMode}
                                                      onChange={e => setSourceMode(e.target.value as any)}>
                    <option value="GROUND_TRUTH">Ground truth — validate reconciliation logic</option>
                    <option value="MODEL_OUTPUT">EXP-006B model output — end-to-end behavior</option>
                </select></label>
                <button className="button"
                        disabled={busy || !eob || !bill}>{busy ? 'Reconciling…' : 'Reconcile documents'}</button>
            </form>
            {error && <div className="warning" style={{marginTop: 16}}>{error}</div>}
        </section>
        {result && <section className="card" ref={resultRef}>
            <div className="sectionRow">
                <div>
                    <div className="eyebrow">{selectedRunId ? 'Saved reconciliation' : 'Reconciliation result'}</div>
                    <h2 style={{marginBottom: 4}}>{result.eob.filename} ↔ {result.medical_bill.filename}</h2>
                    <div
                        className="muted">Source: {badge(result.source_mode)}{typeof result.episode_score === 'number' ? ` · episode score ${result.episode_score.toFixed(1)}/100` : ''}{typeof result.evidence_coverage === 'number' ? ` · coverage ${result.evidence_coverage.toFixed(0)}%` : ''}</div>
                </div>
                <div className="reconBadges"><span
                    className={`reconBadge ${result.pair_status === 'LIKELY_SAME_EPISODE' ? 'ok' : result.pair_status === 'UNLIKELY_MATCH' ? 'bad' : 'warnBadge'}`}>{badge(result.pair_status)}</span><span
                    className={`reconBadge ${result.overall_status === 'CONSISTENT' ? 'ok' : result.overall_status === 'MISMATCH' ? 'bad' : 'warnBadge'}`}>{badge(result.overall_status)}</span>
                </div>
            </div>
            <div
                className={`reconSummary ${result.overall_status === 'CONSISTENT' ? 'okBox' : result.overall_status === 'MISMATCH' ? 'badBox' : 'neutralBox'}`}>{result.summary}</div>
            <h3>Evidence comparison</h3>
            <div className="reconGrid">{result.comparisons.map(c => <div className="fieldCard" key={c.comparison_key}>
                <div className="sectionRow">
                    <div><b>{c.label}</b>
                        <div className="muted" style={{fontSize: 12, marginTop: 3}}>{c.category}</div>
                    </div>
                    <span
                        className={`reconBadge ${c.status === 'MATCH' ? 'ok' : c.status === 'MISMATCH' ? 'bad' : 'warnBadge'}`}>{badge(c.status)}</span>
                </div>
                <div className="comparePair">
                    <div>
                        <span>EOB{c.eob_field_name ? ` · ${c.eob_field_name}` : ''}</span><b>{c.eob_value || '—'}</b>{c.eob_page_number &&
                        <small>Page {c.eob_page_number}</small>}</div>
                    <div>
                        <span>Medical bill{c.bill_field_name ? ` · ${c.bill_field_name}` : ''}</span><b>{c.bill_value || '—'}</b>{c.bill_page_number &&
                        <small>Page {c.bill_page_number}</small>}</div>
                </div>
                {typeof c.difference_amount === 'number' &&
                    <div className="muted" style={{fontSize: 12, marginTop: 8}}>Bill − EOB difference:
                        ${c.difference_amount.toFixed(2)}</div>}<p style={{
                marginBottom: 0,
                fontSize: 13
            }}>{c.rationale}</p>{(c.eob_evidence_text || c.bill_evidence_text) && <details style={{marginTop: 10}}>
                <summary>Source evidence</summary>
                {c.eob_evidence_text && <p><b>EOB:</b> {c.eob_evidence_text}</p>}{c.bill_evidence_text &&
                <p><b>Bill:</b> {c.bill_evidence_text}</p>}</details>}</div>)}</div>
        </section>}
        <section className="card"><h2>Recent reconciliations</h2>
            <table className="table">
                <thead>
                <tr>
                    <th>EOB</th>
                    <th>Medical bill</th>
                    <th>Source</th>
                    <th>Pair status</th>
                    <th>Outcome</th>
                    <th>Created</th>
                    <th></th>
                </tr>
                </thead>
                <tbody>{history.map(r => <tr key={r.id}
                                             style={selectedRunId === r.id ? {background: '#f4f7fb'} : undefined}>
                    <td>{r.eob_filename}</td>
                    <td>{r.bill_filename}</td>
                    <td>{badge(r.source_mode)}</td>
                    <td><span className="status">{badge(r.pair_status)}</span></td>
                    <td><span className="status">{badge(r.overall_status)}</span></td>
                    <td>{new Date(r.created_at).toLocaleString()}</td>
                    <td>
                        <button className="smallButton" onClick={() => openRun(r.id)}>View</button>
                    </td>
                </tr>)}{!history.length && <tr>
                    <td colSpan={7} className="muted">No reconciliation runs yet.</td>
                </tr>}</tbody>
            </table>
        </section>
    </main>
}
