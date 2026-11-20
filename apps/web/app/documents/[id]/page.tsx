'use client'

import {useEffect, useState} from 'react'

const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'

type Doc = {
    id: string
    original_filename: string
    file_size: number
    page_count?: number
    source_type: string
    processing_status: string
    sha256: string
    created_at: string
    error_message?: string
}

type Page = {
    page_number: number
    text: string
    width?: number
    height?: number
    extraction_source?: 'NATIVE_TEXT' | 'OCR' | 'HYBRID'
    native_word_count?: number
    ocr_word_count?: number
    ocr_confidence?: number
    image_area_ratio?: number
}

type GTField = {
    field_name: string
    raw_value: string
    normalized_value: string
    page_number?: number
}

type ResearchMetadata = {
    corpus_source: 'PUBLIC_SAMPLE' | 'SYNTHETIC' | 'DEIDENTIFIED_RESEARCH' | 'OTHER'
    source_organization: string
    source_url: string
    template_family: string
    rights_notes: string
    inclusion_status: 'CANDIDATE' | 'INCLUDED' | 'EXCLUDED'
    exclusion_reason: string
    research_notes: string
}

const FIELD_PRESETS: Record<string, string[]> = {
    EOB: ['provider_name', 'insurer_name', 'claim_number', 'service_date', 'amount_billed', 'allowed_amount', 'plan_paid', 'patient_responsibility', 'deductible', 'copay', 'coinsurance', 'claim_status', 'reason_codes'],
    MEDICAL_BILL: ['provider_name', 'account_number', 'service_date', 'statement_date', 'total_charges', 'insurance_adjustment', 'insurance_payment', 'patient_payment', 'balance_due', 'due_date'],
    CLAIM_DENIAL: ['insurer_name', 'provider_name', 'claim_number', 'service_date', 'denial_date', 'denied_service', 'denied_amount', 'denial_reason', 'reason_code', 'appeal_deadline'],
    OTHER: [],
}

type LayoutElement = {
    id: string
    page_number: number
    order: number
    element_type: string
    extraction_source: 'NATIVE_TEXT' | 'OCR'
    text: string
    x1: number
    y1: number
    x2: number
    y2: number
    x1_normalized: number
    y1_normalized: number
    x2_normalized: number
    y2_normalized: number
    confidence?: number
    block_number?: number
    line_number?: number
    word_number?: number
}

export default function DocumentPage({params}: { params: Promise<{ id: string }> }) {
    const [id, setId] = useState('')
    const [doc, setDoc] = useState<Doc | null>(null)
    const [pages, setPages] = useState<Page[]>([])
    const [layoutPage, setLayoutPage] = useState(1)
    const [layout, setLayout] = useState<LayoutElement[]>([])
    const [layoutLoading, setLayoutLoading] = useState(false)
    const [reprocessMessage, setReprocessMessage] = useState('')
    const [gtType, setGtType] = useState('EOB')
    const [gtBy, setGtBy] = useState('')
    const [gtStatus, setGtStatus] = useState('DRAFT')
    const [gtFields, setGtFields] = useState<GTField[]>([
        {field_name: 'provider_name', raw_value: '', normalized_value: ''},
    ])
    const [gtMessage, setGtMessage] = useState('')
    const [researchMeta, setResearchMeta] = useState<ResearchMetadata>({
        corpus_source: 'PUBLIC_SAMPLE',
        source_organization: '',
        source_url: '',
        template_family: '',
        rights_notes: '',
        inclusion_status: 'CANDIDATE',
        exclusion_reason: '',
        research_notes: '',
    })
    const [researchMetaMessage, setResearchMetaMessage] = useState('')
    const [runs, setRuns] = useState<any[]>([])

    useEffect(() => {
        params.then((p) => setId(p.id))
    }, [params])

    useEffect(() => {
        if (!id) return

        // Poll only server-owned processing state. Editable research forms are
        // intentionally excluded so unsaved user input is never overwritten.
        const loadLiveData = async () => {
            const d = await fetch(`${API}/documents/${id}`, {cache: 'no-store'})
            if (d.ok) setDoc(await d.json())

            const c = await fetch(`${API}/documents/${id}/content`, {cache: 'no-store'})
            if (c.ok) setPages((await c.json()).pages || [])

            const pr = await fetch(`${API}/documents/${id}/processing-runs`, {cache: 'no-store'})
            if (pr.ok) setRuns(await pr.json())
        }

        loadLiveData()
        const timer = setInterval(loadLiveData, 3000)
        return () => clearInterval(timer)
    }, [id])

    useEffect(() => {
        if (!id) return

        // Load editable annotation state once when navigating to a document.
        // From this point onward the form is controlled locally until Save is
        // clicked, preventing background polling from erasing unsaved changes.
        const loadEditableData = async () => {
            const g = await fetch(`${API}/documents/${id}/ground-truth`, {cache: 'no-store'})
            if (g.ok) {
                const j = await g.json()
                if (j.exists) {
                    setGtType(j.document_type)
                    setGtBy(j.annotated_by || '')
                    setGtStatus(j.review_status)
                    setGtFields(
                        j.fields?.length
                            ? j.fields
                            : [{field_name: 'provider_name', raw_value: '', normalized_value: ''}],
                    )
                }
            }

            const rm = await fetch(`${API}/documents/${id}/research-metadata`, {cache: 'no-store'})
            if (rm.ok) {
                const j = await rm.json()
                setResearchMeta({
                    corpus_source: j.corpus_source || 'PUBLIC_SAMPLE',
                    source_organization: j.source_organization || '',
                    source_url: j.source_url || '',
                    template_family: j.template_family || '',
                    rights_notes: j.rights_notes || '',
                    inclusion_status: j.inclusion_status || 'CANDIDATE',
                    exclusion_reason: j.exclusion_reason || '',
                    research_notes: j.research_notes || '',
                })
            }
        }

        loadEditableData()
    }, [id])

    useEffect(() => {
        if (!id) return
        const loadLayout = async () => {
            setLayoutLoading(true)
            try {
                const r = await fetch(`${API}/documents/${id}/layout?page=${layoutPage}`, {cache: 'no-store'})
                if (r.ok) setLayout((await r.json()).elements || [])
            } finally {
                setLayoutLoading(false)
            }
        }
        loadLayout()
    }, [id, layoutPage, doc?.processing_status])

    async function saveGT() {
        setGtMessage('')
        const r = await fetch(`${API}/documents/${id}/ground-truth`, {
            method: 'PUT',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({
                document_type: gtType,
                annotated_by: gtBy,
                review_status: gtStatus,
                annotation_version: 'v1',
                fields: gtFields.filter((f) => f.field_name.trim()),
            }),
        })
        setGtMessage(
            r.ok
                ? 'Ground truth saved.'
                : ((await r.json().catch(() => ({}))).error || 'Could not save ground truth.'),
        )
    }

    async function saveResearchMetadata() {
        setResearchMetaMessage('')
        const r = await fetch(`${API}/documents/${id}/research-metadata`, {
            method: 'PUT',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify(researchMeta),
        })
        setResearchMetaMessage(r.ok ? 'Research metadata saved.' : ((await r.json().catch(() => ({}))).error || 'Could not save research metadata.'))
    }

    function loadPreset() {
        const names = FIELD_PRESETS[gtType] || []
        setGtFields(names.map((field_name) => ({field_name, raw_value: '', normalized_value: ''})))
    }

    async function reprocess() {
        setReprocessMessage('Starting layout extraction...')
        const r = await fetch(`${API}/documents/${id}/reprocess`, {method: 'POST'})
        if (r.ok) {
            setReprocessMessage('Reprocessing started. Layout data will refresh when complete.')
        } else {
            setReprocessMessage((await r.json().catch(() => ({}))).error || 'Could not start reprocessing.')
        }
    }

    function updateField(i: number, k: keyof GTField, v: string) {
        setGtFields((a) =>
            a.map((f, n) => {
                if (n !== i) return f
                if (k === 'page_number') return {...f, page_number: v ? Number(v) : undefined}
                return {...f, [k]: v}
            }),
        )
    }

    if (!doc) return <main className="shell">Loading…</main>

    const pageInfo = pages.find((p) => p.page_number === layoutPage)

    return (
        <main className="shell">
            <p>
                <a className="link" href="/">← Documents</a> ·{' '}
                <a className="link" href="/research">Research</a>
            </p>
            <h1>{doc.original_filename}</h1>

            <section className="card">
                <div className="sectionRow">
                    <div className="meta">
                        <b>Status</b><span>{doc.processing_status}</span>
                        <b>Source</b><span>{doc.source_type}</span>
                        <b>Pages</b><span>{doc.page_count ?? '—'}</span>
                        <b>Size</b><span>{Math.round(doc.file_size / 1024)} KB</span>
                        <b>SHA-256</b><span style={{wordBreak: 'break-all'}}>{doc.sha256}</span>
                    </div>
                    <button className="button" onClick={reprocess} disabled={doc.processing_status === 'PARSING'}>
                        {doc.processing_status === 'PARSING' ? 'Processing…' : 'Reprocess layout'}
                    </button>
                </div>
                {reprocessMessage && <p className="muted">{reprocessMessage}</p>}
                {doc.error_message && <p>{doc.error_message}</p>}
            </section>

            <div className="grid">
                <section className="card">
                    <h2>Original PDF</h2>
                    <iframe className="pdf" src={`${API}/documents/${id}/file`}/>
                </section>
                <section className="card">
                    <h2>Parsed content</h2>
                    <div className="pageText">
                        {pages.length
                            ? pages.map((p) => (
                                <div key={p.page_number}>
                                    <b>Page {p.page_number}</b>
                                    {p.extraction_source && (
                                        <span className="muted" style={{marginLeft: 8}}>
                        {p.extraction_source}
                                            {p.native_word_count != null ? ` · native ${p.native_word_count}` : ''}
                                            {p.ocr_word_count ? ` · OCR ${p.ocr_word_count}` : ''}
                                            {p.image_area_ratio != null ? ` · image ${(p.image_area_ratio * 100).toFixed(0)}%` : ''}
                                            {p.ocr_confidence != null ? ` · OCR conf ${(p.ocr_confidence * 100).toFixed(0)}%` : ''}
                      </span>
                                    )}{'\n'}
                                    {p.text}{'\n\n'}
                                </div>
                            ))
                            : 'Parsed text will appear when processing completes.'}
                    </div>
                </section>
            </div>

            <section className="card">
                <div className="sectionRow">
                    <div>
                        <h2>Layout structure</h2>
                        <div className="muted">
                            Word-level positions retained for layout-aware experiments. Coordinates are stored both in
                            PDF units and normalized to 0–1.
                        </div>
                    </div>
                    <label className="compactLabel">
                        Page
                        <select value={layoutPage} onChange={(e) => setLayoutPage(Number(e.target.value))}>
                            {(pages.length ? pages : [{page_number: 1, text: ''}]).map((p) => (
                                <option key={p.page_number} value={p.page_number}>{p.page_number}</option>
                            ))}
                        </select>
                    </label>
                </div>
                <div className="layoutSummary">
                    <span><b>{layout.length}</b> words</span>
                    <span><b>{pageInfo?.width ? Math.round(pageInfo.width) : '—'}</b> page width</span>
                    <span><b>{pageInfo?.height ? Math.round(pageInfo.height) : '—'}</b> page height</span>
                    <span><b>{layout.filter((e) => e.extraction_source === 'OCR').length}</b> OCR words</span>
                </div>
                {layoutLoading ? (
                    <p className="muted">Loading layout…</p>
                ) : layout.length ? (
                    <div className="layoutTableWrap">
                        <table className="table layoutTable">
                            <thead>
                            <tr>
                                <th>#</th>
                                <th>Text</th>
                                <th>Source</th>
                                <th>X1</th>
                                <th>Y1</th>
                                <th>X2</th>
                                <th>Y2</th>
                                <th>Confidence</th>
                            </tr>
                            </thead>
                            <tbody>
                            {layout.map((e) => (
                                <tr key={e.id}>
                                    <td>{e.order}</td>
                                    <td>{e.text}</td>
                                    <td><span className="status">{e.extraction_source}</span></td>
                                    <td>{e.x1_normalized.toFixed(4)}</td>
                                    <td>{e.y1_normalized.toFixed(4)}</td>
                                    <td>{e.x2_normalized.toFixed(4)}</td>
                                    <td>{e.y2_normalized.toFixed(4)}</td>
                                    <td>{e.confidence == null ? '—' : e.confidence.toFixed(3)}</td>
                                </tr>
                            ))}
                            </tbody>
                        </table>
                    </div>
                ) : (
                    <p className="muted">
                        No layout elements stored yet. Click <b>Reprocess layout</b> for documents uploaded before the
                        layout-aware parser was added.
                    </p>
                )}
            </section>

            <section className="card">
                <div className="sectionRow">
                    <div>
                        <h2>Research corpus metadata</h2>
                        <div className="muted">Record provenance and template family before including this document in a
                            dataset.
                        </div>
                    </div>
                    <button className="button" onClick={saveResearchMetadata}>Save metadata</button>
                </div>
                {researchMetaMessage && <p className="muted">{researchMetaMessage}</p>}
                <div className="form">
                    <div className="two">
                        <label>Corpus source
                            <select value={researchMeta.corpus_source} onChange={(e) => setResearchMeta({
                                ...researchMeta,
                                corpus_source: e.target.value as ResearchMetadata['corpus_source']
                            })}>
                                <option>PUBLIC_SAMPLE</option>
                                <option>SYNTHETIC</option>
                                <option>DEIDENTIFIED_RESEARCH</option>
                                <option>OTHER</option>
                            </select>
                        </label>
                        <label>Inclusion status
                            <select value={researchMeta.inclusion_status} onChange={(e) => setResearchMeta({
                                ...researchMeta,
                                inclusion_status: e.target.value as ResearchMetadata['inclusion_status']
                            })}>
                                <option>CANDIDATE</option>
                                <option>INCLUDED</option>
                                <option>EXCLUDED</option>
                            </select>
                        </label>
                    </div>
                    <div className="two">
                        <label>Source organization<input value={researchMeta.source_organization}
                                                         onChange={(e) => setResearchMeta({
                                                             ...researchMeta,
                                                             source_organization: e.target.value
                                                         })} placeholder="e.g. CMS, insurer, provider"/></label>
                        <label>Template family<input value={researchMeta.template_family}
                                                     onChange={(e) => setResearchMeta({
                                                         ...researchMeta,
                                                         template_family: e.target.value
                                                     })} placeholder="e.g. insurer-a-eob-2026"/></label>
                    </div>
                    <label>Source URL<input value={researchMeta.source_url} onChange={(e) => setResearchMeta({
                        ...researchMeta,
                        source_url: e.target.value
                    })} placeholder="Public source or repository URL"/></label>
                    <label>Rights / usage notes<textarea rows={2} value={researchMeta.rights_notes}
                                                         onChange={(e) => setResearchMeta({
                                                             ...researchMeta,
                                                             rights_notes: e.target.value
                                                         })}
                                                         placeholder="Public sample, synthetic generation method, de-identification notes, etc."/></label>
                    {researchMeta.inclusion_status === 'EXCLUDED' &&
                        <label>Exclusion reason<textarea rows={2} value={researchMeta.exclusion_reason}
                                                         onChange={(e) => setResearchMeta({
                                                             ...researchMeta,
                                                             exclusion_reason: e.target.value
                                                         })}/></label>}
                    <label>Research notes<textarea rows={2} value={researchMeta.research_notes}
                                                   onChange={(e) => setResearchMeta({
                                                       ...researchMeta,
                                                       research_notes: e.target.value
                                                   })}/></label>
                </div>
            </section>

            <section className="card">
                <div className="sectionRow">
                    <div>
                        <h2>Ground truth</h2>
                        <div className="muted">Human annotations become the answer key for classification and extraction
                            experiments.
                        </div>
                    </div>
                    <div className="actionRow">
                        <button className="smallButton secondary" type="button"
                                onClick={loadPreset}>Load {gtType} fields
                        </button>
                        <button className="button" onClick={saveGT}>Save annotation</button>
                    </div>
                </div>
                {gtMessage && <p className="muted">{gtMessage}</p>}
                <div className="form">
                    <div className="two">
                        <label>Document type
                            <select value={gtType} onChange={(e) => setGtType(e.target.value)}>
                                <option>EOB</option>
                                <option>MEDICAL_BILL</option>
                                <option>CLAIM_DENIAL</option>
                                <option>OTHER</option>
                            </select>
                        </label>
                        <label>Review status
                            <select value={gtStatus} onChange={(e) => setGtStatus(e.target.value)}>
                                <option>DRAFT</option>
                                <option>REVIEWED</option>
                                <option>APPROVED</option>
                            </select>
                        </label>
                    </div>
                    <label>Annotated by
                        <input value={gtBy} onChange={(e) => setGtBy(e.target.value)}
                               placeholder="Your name or identifier"/>
                    </label>
                    {gtFields.map((f, i) => (
                        <div className="fieldCard" key={i}>
                            <div className="two">
                                <label>Field name<input value={f.field_name}
                                                        onChange={(e) => updateField(i, 'field_name', e.target.value)}/></label>
                                <label>Page<input type="number" min="1" value={f.page_number ?? ''}
                                                  onChange={(e) => updateField(i, 'page_number', e.target.value)}/></label>
                            </div>
                            <div className="two">
                                <label>Raw value<input value={f.raw_value}
                                                       onChange={(e) => updateField(i, 'raw_value', e.target.value)}/></label>
                                <label>Normalized value<input value={f.normalized_value}
                                                              onChange={(e) => updateField(i, 'normalized_value', e.target.value)}/></label>
                            </div>
                        </div>
                    ))}
                    <button className="button secondary" type="button" onClick={() => setGtFields((a) => [...a, {
                        field_name: '',
                        raw_value: '',
                        normalized_value: ''
                    }])}>+ Add field
                    </button>
                </div>
            </section>

            <section className="card">
                <h2>Processing runs</h2>
                <table className="table">
                    <thead>
                    <tr>
                        <th>Pipeline</th>
                        <th>Version</th>
                        <th>Status</th>
                        <th>Started</th>
                    </tr>
                    </thead>
                    <tbody>
                    {runs.map((r) => (
                        <tr key={r.id}>
                            <td>{r.pipeline_name}</td>
                            <td>{r.pipeline_version}</td>
                            <td><span className="status">{r.status}</span></td>
                            <td>{r.started_at ? new Date(r.started_at).toLocaleString() : '—'}</td>
                        </tr>
                    ))}
                    {!runs.length && <tr>
                        <td colSpan={4} className="muted">No processing runs yet.</td>
                    </tr>}
                    </tbody>
                </table>
            </section>
        </main>
    )
}
