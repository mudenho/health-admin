'use client'
import {FormEvent, useEffect, useState} from 'react'

type Doc = {
    id: string;
    original_filename: string;
    file_size: number;
    page_count?: number;
    source_type: string;
    processing_status: string;
    created_at: string
}
const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'
export default function Home() {
    const [docs, setDocs] = useState<Doc[]>([]), [busy, setBusy] = useState(false), [error, setError] = useState('')
    const load = async () => {
        try {
            const r = await fetch(`${API}/documents`, {cache: 'no-store'});
            setDocs(await r.json())
        } catch {
            setError('Could not reach the API.')
        }
    }
    useEffect(() => {
        load();
        const i = setInterval(load, 3000);
        return () => clearInterval(i)
    }, [])

    async function upload(e: FormEvent<HTMLFormElement>) {
        e.preventDefault();
        setError('');
        const form = e.currentTarget;
        const input = form.elements.namedItem('file') as HTMLInputElement;
        if (!input.files?.[0]) return;
        setBusy(true);
        const fd = new FormData();
        fd.append('file', input.files[0]);
        const r = await fetch(`${API}/documents`, {method: 'POST', body: fd});
        if (!r.ok) {
            const j = await r.json().catch(() => ({}));
            setError(j.error || 'Upload failed')
        } else {
            form.reset();
            await load()
        }
        setBusy(false)
    }

    return <main className="shell">
        <div className="top">
            <div>
                <div className="eyebrow">CSE 6950 · Research Prototype</div>
                <h1 className="title">Health Admin</h1>
                <div className="muted">Document ingestion and research infrastructure · <a className="link"
                                                                                           href="/research">Research</a> · <a
                    className="link" href="/research/explanations">Explanations</a> · <a className="link"
                                                                                         href="/reconciliation">Reconciliation</a> · <a
                    className="link" href="/prototype">Integrated prototype</a></div>
            </div>
        </div>
        <div className="warning"><b>Research prototype.</b> Do not upload real patient health information (PHI).</div>
        <section className="card"><h2>Upload document</h2>
            <form className="upload" onSubmit={upload}><input name="file" type="file" accept="application/pdf"
                                                              required/>
                <button className="button" disabled={busy}>{busy ? 'Uploading…' : 'Upload PDF'}</button>
            </form>
            {error && <p>{error}</p>}</section>
        <section className="card"><h2>Documents</h2>
            <table className="table">
                <thead>
                <tr>
                    <th>Filename</th>
                    <th>Source</th>
                    <th>Pages</th>
                    <th>Status</th>
                    <th>Uploaded</th>
                </tr>
                </thead>
                <tbody>{docs.map(d => <tr key={d.id}>
                    <td><a className="link" href={`/documents/${d.id}`}>{d.original_filename}</a></td>
                    <td>{d.source_type === 'UNKNOWN' ? '—' : d.source_type.replaceAll('_', ' ')}</td>
                    <td>{d.page_count ?? '—'}</td>
                    <td><span className="status">{d.processing_status}</span></td>
                    <td>{new Date(d.created_at).toLocaleString()}</td>
                </tr>)}{!docs.length && <tr>
                    <td colSpan={5} className="muted">No documents uploaded yet.</td>
                </tr>}</tbody>
            </table>
        </section>
    </main>
}
