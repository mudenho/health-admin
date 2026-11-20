'use client'

import {FormEvent, useEffect, useState} from 'react'

const API = process.env.NEXT_PUBLIC_API_BASE_URL || 'http://localhost:7001/api/v1'
type Dataset = { id: string; name: string; version: string; description?: string; document_count: number }
type Experiment = {
    id: string;
    name: string;
    pipeline_name: string;
    pipeline_version: string;
    model_name: string;
    dataset_id: string;
    status: string
}
type Doc = { id: string; original_filename: string; processing_status: string; source_type: string }
type DatasetDoc = Doc & {
    document_id: string;
    split: string;
    document_type?: string;
    review_status?: string;
    corpus_source?: string;
    inclusion_status?: string;
    source_organization?: string;
    template_family?: string
}
type SplitReadiness = {
    total: number;
    ready: number;
    by_class: Record<string, number>;
    draft_ground_truth: number;
    unparsed: number;
    missing_ground_truth: number;
    missing_research_metadata: number;
    not_included: number
}
type Readiness = {
    dataset_id: string;
    ready_for_validation_baseline: boolean;
    required: string[];
    template_leakage: { template_family: string; split_count: number; splits: string }[];
    splits: Record<string, SplitReadiness>
}

type ExtractionFieldAudit = {
    document_type: string;
    field_name: string;
    canonical_name: string;
    annotated_docs: number;
    present_docs: number;
    development_present: number;
    validation_present: number;
    test_present: number;
    raw_value_count: number;
    normalized_value_count: number;
    page_evidence_count: number;
    presence_rate: number;
    tier: string
}
type ExtractionClassAudit = {
    document_type: string;
    scope: string;
    total_docs: number;
    splits: Record<string, number>;
    field_count: number;
    core_fields: number;
    extended_fields: number;
    rare_fields: number
}
type ExtractionQuality = {
    dataset_documents: number;
    primary_extraction_documents: number;
    other_documents: number;
    missing_ground_truth: number;
    unreviewed_ground_truth: number;
    primary_documents_without_fields: number;
    present_field_rows: number;
    explicit_absent_field_rows: number;
    present_rows_missing_page_evidence: number;
    template_placeholder_rows: number;
    raw_present_normalized_missing: number;
    normalized_present_raw_missing: number;
    canonical_name_conflicts: number
}
type ExtractionReadiness = {
    dataset_id: string;
    dataset_name: string;
    dataset_version: string;
    benchmark_name: string;
    ready_for_extraction_benchmark: boolean;
    primary_classes: string[];
    other_policy: string;
    tier_criteria: Record<string, string>;
    classes: ExtractionClassAudit[];
    fields: ExtractionFieldAudit[];
    quality: ExtractionQuality;
    name_conflicts: { document_type: string; canonical_name: string; field_names: string[] }[];
    warnings: string[]
}
type FrozenExtractionBenchmark = {
    id: string;
    dataset_id: string;
    name: string;
    version: string;
    status: string;
    source_dataset_name: string;
    source_dataset_version: string;
    primary_classes: string[];
    other_policy: string;
    evaluation_rules: Record<string, unknown>;
    audit_summary: Record<string, unknown>;
    frozen_at: string;
    document_count: number;
    field_definition_count: number;
    ground_truth_row_count: number;
    present_count: number;
    absent_count: number;
    template_placeholder_count: number
}
type Prediction = {
    document_id: string;
    filename: string;
    split: string;
    actual_class: string;
    predicted_class: string;
    confidence: number;
    correct: boolean
}
type ExperimentResults = {
    experiment_id: string;
    evaluation_split: string;
    training_sample_count: number;
    evaluation_sample_count: number;
    metrics: { accuracy: number; macro_precision: number; macro_recall: number; macro_f1: number };
    label_order: string[];
    confusion_matrix: number[][];
    per_class: Record<string, { precision: number; recall: number; f1: number; support: number }>;
    training_class_counts: Record<string, number>;
    evaluation_class_counts: Record<string, number>;
    model: Record<string, unknown>;
    predictions: Prediction[]
}
type MultimodalJob = {
    document_id: string;
    filename: string;
    status: string;
    attempt_count: number;
    provider_attempt_count?: number;
    provider_attempt_day?: string;
    predicted_class?: string;
    confidence?: number;
    error?: string;
    next_retry_at?: string
}
type MultimodalProgress = {
    experiment_id: string;
    evaluation_split?: string;
    status: string;
    total: number;
    pending: number;
    processing: number;
    rate_limited: number;
    retry_scheduled: number;
    deferred_provider: number;
    completed: number;
    failed: number;
    cancelled?: number;
    provider_pause_count?: number;
    provider_next_retry_at?: string;
    jobs: MultimodalJob[]
}
type ExtractionPrediction = {
    document_id: string;
    document_type: string;
    field_name: string;
    tier: string;
    actual_state: string;
    predicted_state: string;
    actual_value: string;
    predicted_value: string;
    presence_correct: boolean;
    value_correct: boolean;
    field_correct: boolean;
    confidence: number
}
type ExtractionResults = {
    experiment_id: string;
    evaluation_split: string;
    metrics: {
        scorable_rows: number;
        documents: number;
        present_rows: number;
        presence_precision: number;
        presence_recall: number;
        presence_f1: number;
        normalized_value_accuracy: number;
        field_exact_accuracy: number;
        all_core_fields_correct_rate: number;
        all_core_fields_correct_documents: number
    };
    model: Record<string, unknown>;
    predictions: ExtractionPrediction[]
}

const pct = (v: number) => `${(v * 100).toFixed(1)}%`

export default function ResearchPage() {
    const [datasets, setDatasets] = useState<Dataset[]>([]), [experiments, setExperiments] = useState<Experiment[]>([]), [docs, setDocs] = useState<Doc[]>([]), [datasetDocs, setDatasetDocs] = useState<DatasetDoc[]>([])
    const [selectedDataset, setSelectedDataset] = useState(''), [selectedDoc, setSelectedDoc] = useState(''), [split, setSplit] = useState('DEVELOPMENT')
    const [datasetName, setDatasetName] = useState('health-admin'), [datasetVersion, setDatasetVersion] = useState('v1'), [datasetDesc, setDatasetDesc] = useState('Initial research dataset.'), [datasetBusy, setDatasetBusy] = useState(false)
    const [expName, setExpName] = useState('EXP-001 Text Baseline'), [expPipeline, setExpPipeline] = useState('text_tfidf_logreg'), [expPipelineVersion, setExpPipelineVersion] = useState('v1'), [expModel, setExpModel] = useState('TF-IDF + Logistic Regression'), [expProviderModel, setExpProviderModel] = useState('gemini-3.8-flash'), [expDataset, setExpDataset] = useState(''), [expBusy, setExpBusy] = useState(false), [assignBusy, setAssignBusy] = useState(false)
    const [runBusy, setRunBusy] = useState(''), [extractionFinalProgress, setExtractionFinalProgress] = useState<Record<string, MultimodalProgress>>({}), [reprocessBusy, setReprocessBusy] = useState(false), [freezeBusy, setFreezeBusy] = useState(false), [progress, setProgress] = useState<Record<string, MultimodalProgress>>({}), [finalTestDone, setFinalTestDone] = useState<Record<string, boolean>>({}), [error, setError] = useState(''), [notice, setNotice] = useState(''), [readiness, setReadiness] = useState<Readiness | null>(null), [extractionReadiness, setExtractionReadiness] = useState<ExtractionReadiness | null>(null), [extractionBenchmark, setExtractionBenchmark] = useState<FrozenExtractionBenchmark | null>(null), [auditClass, setAuditClass] = useState('CLAIM_DENIAL'), [results, setResults] = useState<ExperimentResults | null>(null), [resultsName, setResultsName] = useState(''), [extractionResults, setExtractionResults] = useState<ExtractionResults | null>(null), [extractionResultsName, setExtractionResultsName] = useState('')
    const load = async () => {
        try {
            const [d, e, docsRes] = await Promise.all([fetch(`${API}/datasets`, {cache: 'no-store'}), fetch(`${API}/experiments`, {cache: 'no-store'}), fetch(`${API}/documents`, {cache: 'no-store'})]);
            if (d.ok) {
                const next = await d.json();
                setDatasets(next);
                if (!selectedDataset && next[0]) setSelectedDataset(next[0].id);
                if (!expDataset && next[0]) setExpDataset(next[0].id)
            }
            if (e.ok) setExperiments(await e.json());
            if (docsRes.ok) setDocs(await docsRes.json())
        } catch {
            setError('Could not reach the API.')
        }
    }
    const loadMultimodalProgress = async (id: string) => {
        try {
            const r = await fetch(`${API}/experiments/${id}/multimodal-progress`, {cache: 'no-store'});
            if (r.ok) {
                const body = await r.json();
                setProgress(prev => ({...prev, [id]: body}))
            }
        } catch {
        }
    }
    const loadMultimodalExtractionProgress = async (id: string) => {
        try {
            const r = await fetch(`${API}/experiments/${id}/multimodal-extraction-progress`, {cache: 'no-store'});
            if (r.ok) {
                const body = await r.json();
                setProgress(prev => ({...prev, [id]: body}))
            }
        } catch {
        }
    }
    const loadFinalTestStatus = async (id: string) => {
        try {
            const r = await fetch(`${API}/experiments/${id}/final-test-results`, {cache: 'no-store'});
            setFinalTestDone(prev => ({...prev, [id]: r.ok}))
        } catch {
        }
    }
    const loadExtractionFinalTestProgress = async (id: string) => {
        try {
            const r = await fetch(`${API}/experiments/${id}/extraction-final-test-progress`, {cache: 'no-store'});
            if (r.ok) {
                const body = await r.json();
                setExtractionFinalProgress(prev => ({...prev, [id]: body}))
            }
        } catch {
        }
    }
    const loadDatasetDocs = async (id: string) => {
        if (!id) {
            setDatasetDocs([]);
            setReadiness(null);
            setExtractionReadiness(null);
            setExtractionBenchmark(null);
            return
        }
        const [docsRes, readyRes, extractRes, benchmarkRes] = await Promise.all([fetch(`${API}/datasets/${id}/documents`, {cache: 'no-store'}), fetch(`${API}/datasets/${id}/classification-readiness`, {cache: 'no-store'}), fetch(`${API}/datasets/${id}/extraction-readiness`, {cache: 'no-store'}), fetch(`${API}/datasets/${id}/extraction-benchmark`, {cache: 'no-store'})]);
        if (docsRes.ok) setDatasetDocs(await docsRes.json());
        if (readyRes.ok) setReadiness(await readyRes.json());
        if (extractRes.ok) setExtractionReadiness(await extractRes.json());
        setExtractionBenchmark(benchmarkRes.ok ? await benchmarkRes.json() : null)
    }
    useEffect(() => {
        load()
    }, [])
    useEffect(() => {
        loadDatasetDocs(selectedDataset)
    }, [selectedDataset])
    useEffect(() => {
        const active = experiments.filter(x => ['multimodal_zero_shot', 'multimodal_extraction'].includes(x.pipeline_name) && ['QUEUED', 'RUNNING', 'WAITING_FOR_QUOTA', 'WAITING_FOR_RETRY', 'WAITING_FOR_PROVIDER', 'PARTIAL_FAILURE'].includes(x.status));
        if (!active.length) return;
        const tick = () => {
            active.forEach(x => x.pipeline_name === 'multimodal_extraction' ? loadMultimodalExtractionProgress(x.id) : loadMultimodalProgress(x.id));
            load()
        };
        tick();
        const timer = setInterval(tick, 3000);
        return () => clearInterval(timer)
    }, [experiments.map(x => `${x.id}:${x.status}`).join('|')])
    useEffect(() => {
        experiments.filter(x => x.pipeline_name === 'multimodal_zero_shot' && x.status === 'COMPLETED').forEach(x => loadFinalTestStatus(x.id))
    }, [experiments.map(x => `${x.id}:${x.status}`).join('|')])
    useEffect(() => {
        const selected = experiments.filter(x => x.pipeline_name === 'multimodal_extraction' && x.pipeline_version === 'v2' && x.status === 'COMPLETED');
        if (!selected.length) return;
        const tick = () => selected.forEach(x => loadExtractionFinalTestProgress(x.id));
        tick();
        const timer = setInterval(tick, 3000);
        return () => clearInterval(timer)
    }, [experiments.map(x => `${x.id}:${x.status}`).join('|')])

    async function createDataset(e: FormEvent) {
        e.preventDefault();
        setError('');
        setNotice('');
        setDatasetBusy(true);
        try {
            const r = await fetch(`${API}/datasets`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({name: datasetName, version: datasetVersion, description: datasetDesc})
            });
            if (!r.ok) {
                setError((await r.json().catch(() => ({}))).error || 'Dataset creation failed')
            } else {
                setNotice('Dataset created.');
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setDatasetBusy(false)
        }
    }

    async function assignDocument(e: FormEvent) {
        e.preventDefault();
        setError('');
        setNotice('');
        if (!selectedDataset || !selectedDoc) {
            setError('Select a dataset and document.');
            return
        }
        setAssignBusy(true);
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/documents/${selectedDoc}`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({split})
            });
            if (!r.ok) {
                setError((await r.json().catch(() => ({}))).error || 'Assignment failed')
            } else {
                setNotice('Document assigned.');
                await load();
                await loadDatasetDocs(selectedDataset)
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setAssignBusy(false)
        }
    }

    async function freezeExtractionBenchmark() {
        if (!selectedDataset || !extractionReadiness?.ready_for_extraction_benchmark || extractionBenchmark) return;
        setError('');
        setNotice('');
        setFreezeBusy(true);
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/extraction-benchmark/freeze`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.error || 'Extraction benchmark freeze failed')
            } else {
                setNotice(`${body.name}-${body.version} frozen with ${body.template_placeholder_count} confirmed template placeholders.`);
                await loadDatasetDocs(selectedDataset)
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setFreezeBusy(false)
        }
    }

    async function registerExp004() {
        if (!selectedDataset || !extractionBenchmark) {
            setError('Freeze health-admin-extraction-v1 first.');
            return
        }
        setError('');
        setNotice('');
        setExpBusy(true);
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/register-exp004`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) setError(body.error || 'EXP-004 registration failed'); else {
                setNotice(body.already_exists ? 'EXP-004 is already registered.' : 'EXP-004 registered against the frozen extraction benchmark.');
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setExpBusy(false)
        }
    }

    async function registerExp006() {
        if (!selectedDataset || !extractionBenchmark) {
            setError('Freeze health-admin-extraction-v1 first.');
            return
        }
        setError('');
        setNotice('');
        setExpBusy(true);
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/register-exp006`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) setError(body.error || 'EXP-006 registration failed'); else {
                setNotice(body.already_exists ? 'EXP-006 is already registered.' : 'EXP-006 registered against the frozen extraction benchmark.');
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setExpBusy(false)
        }
    }

    async function registerExp006B() {
        if (!selectedDataset || !extractionBenchmark) {
            setError('Freeze health-admin-extraction-v1 first.');
            return
        }
        setError('');
        setNotice('');
        setExpBusy(true);
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/register-exp006b`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) setError(body.error || 'EXP-006B registration failed'); else {
                setNotice(body.already_exists ? 'EXP-006B is already registered.' : 'EXP-006B registered against the frozen extraction benchmark.');
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setExpBusy(false)
        }
    }

    async function registerExp005() {
        if (!selectedDataset || !extractionBenchmark) {
            setError('Freeze health-admin-extraction-v1 first.');
            return
        }
        setError('');
        setNotice('');
        setExpBusy(true);
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/register-exp005`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) setError(body.error || 'EXP-005 registration failed'); else {
                setNotice(body.already_exists ? 'EXP-005 is already registered.' : 'EXP-005 registered against the same frozen extraction benchmark.');
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setExpBusy(false)
        }
    }

    async function viewExtractionResults(x: Experiment) {
        setError('');
        try {
            const r = await fetch(`${API}/experiments/${x.id}/extraction-results`, {cache: 'no-store'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) setError(body.error || 'Extraction results not available'); else {
                setExtractionResults(body);
                setExtractionResultsName(x.name);
                setResults(null)
            }
        } catch {
            setError('Could not reach the API.')
        }
    }

    async function createExperiment(e: FormEvent) {
        e.preventDefault();
        setError('');
        setNotice('');
        if (!expDataset) {
            setError('Select a dataset.');
            return
        }
        setExpBusy(true);
        try {
            let configuration: Record<string, unknown>;
            let modelVersion = 'scikit-learn';
            let promptVersion = '';
            if (expPipeline === 'layout_tfidf_logreg') {
                configuration = {
                    ngram_min: 1,
                    ngram_max: 2,
                    max_features: 30000,
                    min_df: 1,
                    sublinear_tf: true,
                    class_weight: 'balanced',
                    random_state: 42,
                    max_iter: 2000,
                    layout_rows: 4,
                    layout_columns: 3,
                    include_plain_text: true,
                    include_row_tokens: true,
                    include_column_tokens: true,
                    include_cell_tokens: true,
                    include_page_tokens: true
                }
            } else if (expPipeline === 'multimodal_zero_shot') {
                configuration = {model: expProviderModel, request_timeout_seconds: 120, max_workers: 1};
                modelVersion = 'gemini-api';
                promptVersion = 'health-admin-doc-classification-v1'
            } else {
                configuration = {
                    ngram_min: 1,
                    ngram_max: 2,
                    max_features: 20000,
                    min_df: 1,
                    sublinear_tf: true,
                    class_weight: 'balanced',
                    random_state: 42,
                    max_iter: 2000
                }
            }
            const r = await fetch(`${API}/experiments`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({
                    name: expName,
                    pipeline_name: expPipeline,
                    pipeline_version: expPipelineVersion,
                    model_name: expModel,
                    model_version: modelVersion,
                    prompt_version: promptVersion,
                    dataset_id: expDataset,
                    configuration
                })
            });
            if (!r.ok) {
                setError((await r.json().catch(() => ({}))).error || 'Experiment creation failed')
            } else {
                setNotice('Experiment registered.');
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setExpBusy(false)
        }
    }

    async function reprocessDataset() {
        if (!selectedDataset) {
            setError('Select a dataset.');
            return
        }
        setError('');
        setNotice('');
        setReprocessBusy(true)
        try {
            const r = await fetch(`${API}/datasets/${selectedDataset}/reprocess`, {method: 'POST'})
            const body = await r.json().catch(() => ({}))
            if (!r.ok) {
                setError(body.error || 'Dataset reprocessing failed')
            } else {
                setNotice(`Reprocessing started for ${body.document_count} documents. Documents are processed sequentially; wait until all return to PARSED before running EXP-001B.`);
                await load();
                await loadDatasetDocs(selectedDataset)
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setReprocessBusy(false)
        }
    }

    function loadTextPreset() {
        setExpName('EXP-001B Corrected Text Baseline');
        setExpPipeline('text_tfidf_logreg');
        setExpPipelineVersion('v2');
        setExpModel('TF-IDF + Logistic Regression')
    }

    function loadLayoutPreset() {
        setExpName('EXP-002 Layout-Aware Baseline');
        setExpPipeline('layout_tfidf_logreg');
        setExpPipelineVersion('v1');
        setExpModel('Spatial TF-IDF + Logistic Regression')
    }

    function loadMultimodalPreset() {
        setExpName('EXP-003 Multimodal Zero-Shot');
        setExpPipeline('multimodal_zero_shot');
        setExpPipelineVersion('v1');
        setExpModel('Gemini 3.8 Flash');
        setExpProviderModel('gemini-3.8-flash')
    }

    function loadMultimodal35LitePreset() {
        setExpName('EXP-003B Multimodal Zero-Shot');
        setExpPipeline('multimodal_zero_shot');
        setExpPipelineVersion('v1');
        setExpModel('Gemini 3.5 Flash-Lite');
        setExpProviderModel('gemini-3.5-flash-lite')
    }

    async function runExperiment(x: Experiment) {
        setError('');
        setNotice('');
        setRunBusy(x.id);
        try {
            const endpoint = x.pipeline_name === 'text_rule_extraction' ? 'run-text-extraction-baseline' : x.pipeline_name === 'layout_rule_extraction' ? 'run-layout-extraction-baseline' : x.pipeline_name === 'multimodal_extraction' ? 'run-multimodal-extraction' : x.pipeline_name === 'layout_tfidf_logreg' ? 'run-layout-baseline' : x.pipeline_name === 'multimodal_zero_shot' ? 'run-multimodal' : 'run-text-baseline';
            const r = await fetch(`${API}/experiments/${x.id}/${endpoint}`, {
                method: 'POST',
                headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({evaluation_split: 'VALIDATION'})
            });
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.error || 'Experiment run failed')
            } else if (['multimodal_zero_shot', 'multimodal_extraction'].includes(x.pipeline_name)) {
                setNotice(x.pipeline_name === 'multimodal_extraction' ? `${x.name.startsWith('EXP-006B') ? 'EXP-006B' : 'EXP-006'} multimodal extraction queued. Progress is persisted and TEST remains untouched.` : 'Multimodal validation queued. You can leave this page; progress and completed predictions are persisted.');
                setProgress(prev => ({...prev, [x.id]: body}));
                await load()
            } else if (['text_rule_extraction', 'layout_rule_extraction'].includes(x.pipeline_name)) {
                setNotice(`${x.pipeline_name === 'layout_rule_extraction' ? 'EXP-005' : 'EXP-004'} completed: presence-F1 ${pct(body.metrics.presence_f1)}, normalized value accuracy ${pct(body.metrics.normalized_value_accuracy)}.`);
                await load();
                await viewExtractionResults(x)
            } else {
                setNotice(`Experiment completed.`);
                await load();
                await viewResults(x)
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function retryMultimodal(x: Experiment) {
        setError('');
        setNotice('');
        setRunBusy(x.id);
        try {
            const r = await fetch(`${API}/experiments/${x.id}/retry-multimodal`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.error || 'Retry failed')
            } else {
                setNotice('Failed/ interrupted multimodal documents queued for retry.');
                setProgress(prev => ({...prev, [x.id]: body}));
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function resetMultimodalProviderSession(x: Experiment) {
        if (!confirm('Use this only after changing to a new Gemini API key/project. It preserves completed predictions but clears unfinished Gemini file URIs and quota/provider retry state. Continue?')) return
        setError('');
        setNotice('');
        setRunBusy(x.id)
        try {
            const r = await fetch(`${API}/experiments/${x.id}/reset-multimodal-provider-session`, {method: 'POST'})
            const body = await r.json().catch(() => ({}))
            if (!r.ok) setError(body.error || 'Could not reset multimodal provider session')
            else {
                setNotice('Multimodal provider session reset. Completed predictions were preserved; unfinished documents were re-queued under the current API key.');
                setProgress(prev => ({...prev, [x.id]: body}));
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function stopMultimodal(x: Experiment) {
        setError('');
        setNotice('');
        setRunBusy(x.id);
        try {
            const r = await fetch(`${API}/experiments/${x.id}/stop-multimodal`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.error || 'Experiment could not be stopped')
            } else {
                setNotice(`${x.name} stopped. It will not be resumed by the scheduler.`);
                setProgress(prev => ({...prev, [x.id]: body}));
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function runExtractionFinalTest(x: Experiment) {
        setError('');
        setNotice('');
        setRunBusy(x.id);
        try {
            const r = await fetch(`${API}/experiments/${x.id}/run-extraction-final-test`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.error || 'Final extraction TEST could not be started')
            } else {
                setNotice('Final held-out extraction TEST queued. The selected EXP-006B model/prompt is locked; do not tune from TEST results.');
                setExtractionFinalProgress(prev => ({...prev, [x.id]: body}))
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function finalizeExtractionFinalTest(x: Experiment) {
        setError('');
        setNotice('');
        setRunBusy(x.id);
        try {
            const r = await fetch(`${API}/experiments/${x.id}/finalize-extraction-final-test`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.detail || body.error || 'Final TEST results could not be finalized')
            } else {
                setNotice(body.message || 'Recomputing final TEST metrics from stored completed predictions. Gemini will not be called again.');
                setExtractionFinalProgress(prev => ({...prev, [x.id]: {...(prev[x.id] || {}), status: 'RUNNING'}}))
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function viewExtractionFinalTestResults(x: Experiment) {
        setError('');
        try {
            const r = await fetch(`${API}/experiments/${x.id}/extraction-final-test-results`, {cache: 'no-store'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) setError(body.error || 'Final extraction TEST results are not available'); else {
                setExtractionResults(body);
                setExtractionResultsName(`${x.name} · Final TEST (locked)`);
                setResults(null)
            }
        } catch {
            setError('Could not reach the API.')
        }
    }

    async function runFinalTest(x: Experiment) {
        setError('');
        setNotice('');
        setRunBusy(x.id);
        try {
            const r = await fetch(`${API}/experiments/${x.id}/run-final-test`, {method: 'POST'});
            const body = await r.json().catch(() => ({}));
            if (!r.ok) {
                setError(body.error || 'Final TEST could not be started')
            } else {
                setNotice('Final held-out TEST evaluation queued. This run is locked once completed; do not tune the model from TEST results.');
                setProgress(prev => ({...prev, [x.id]: body}));
                await load()
            }
        } catch {
            setError('Could not reach the API.')
        } finally {
            setRunBusy('')
        }
    }

    async function viewResults(x: Experiment) {
        setError('');
        const r = await fetch(`${API}/experiments/${x.id}/classification-results`, {cache: 'no-store'});
        if (!r.ok) {
            setError((await r.json().catch(() => ({}))).error || 'No results available');
            return
        }
        setResults(await r.json());
        setResultsName(`${x.name} · Validation`)
    }

    async function viewFinalTestResults(x: Experiment) {
        setError('');
        const r = await fetch(`${API}/experiments/${x.id}/final-test-results`, {cache: 'no-store'});
        if (!r.ok) {
            setError((await r.json().catch(() => ({}))).error || 'Final TEST results are not available');
            return
        }
        setResults(await r.json());
        setResultsName(`${x.name} · Final TEST (locked)`)
    }

    return <main className="shell"><p><a className="link" href="/">← Documents</a> · <a className="link"
                                                                                        href="/reconciliation">Reconciliation</a> · <a
        className="link" href="/research/explanations">Explanation study</a> · <a className="link" href="/prototype">Integrated
        prototype</a></p>
        <div className="top">
            <div>
                <div className="eyebrow">CSE 6950 · Research Infrastructure</div>
                <h1 className="title">Research</h1>
                <div className="muted">Datasets, ground truth, reproducible experiments, and text/layout/multimodal
                    classification evaluation
                </div>
            </div>
        </div>
        {error && <div className="warning">{error}</div>}{notice && <div className="notice">{notice}</div>}
        <div className="grid2">
            <section className="card"><h2>Create dataset</h2>
                <form className="form" onSubmit={createDataset}><label>Name<input value={datasetName}
                                                                                  onChange={e => setDatasetName(e.target.value)}/></label><label>Version<input
                    value={datasetVersion} onChange={e => setDatasetVersion(e.target.value)}/></label><label>Description<textarea
                    value={datasetDesc} onChange={e => setDatasetDesc(e.target.value)} rows={3}/></label>
                    <button className="button"
                            disabled={datasetBusy}>{datasetBusy ? 'Creating…' : 'Create dataset'}</button>
                </form>
            </section>
            <section className="card">
                <div className="sectionRow"><h2>Register classification experiment</h2>
                    <div className="actionRow">
                        <button type="button" className="smallButton secondary" onClick={loadTextPreset}>Text preset
                        </button>
                        <button type="button" className="smallButton secondary" onClick={loadLayoutPreset}>EXP-002
                            layout preset
                        </button>
                        <button type="button" className="smallButton secondary" onClick={loadMultimodalPreset}>EXP-003 ·
                            Gemini 3.8
                        </button>
                        <button type="button" className="smallButton secondary"
                                onClick={loadMultimodal35LitePreset}>EXP-003B · Gemini 3.5 Flash-Lite
                        </button>
                        {extractionBenchmark &&
                            <button type="button" className="smallButton secondary" onClick={registerExp004}
                                    disabled={expBusy}>EXP-004 · Text extraction
                                baseline</button>}{extractionBenchmark &&
                        <button type="button" className="smallButton secondary" onClick={registerExp005}
                                disabled={expBusy}>EXP-005 · Layout extraction baseline</button>}{extractionBenchmark &&
                        <button type="button" className="smallButton secondary" onClick={registerExp006}
                                disabled={expBusy}>EXP-006 · Gemini multimodal
                            extraction</button>}{extractionBenchmark &&
                        <button type="button" className="smallButton secondary" onClick={registerExp006B}
                                disabled={expBusy}>EXP-006B · Schema-constrained multimodal</button>}</div>
                </div>
                <form className="form" onSubmit={createExperiment}><label>Name<input required value={expName}
                                                                                     onChange={e => setExpName(e.target.value)}/></label>
                    <div className="two"><label>Pipeline<input value={expPipeline}
                                                               onChange={e => setExpPipeline(e.target.value)}/></label><label>Version<input
                        value={expPipelineVersion} onChange={e => setExpPipelineVersion(e.target.value)}/></label></div>
                    <label>Model<input value={expModel}
                                       onChange={e => setExpModel(e.target.value)}/></label>{expPipeline === 'multimodal_zero_shot' &&
                        <label>Provider model ID<select value={expProviderModel}
                                                        onChange={e => setExpProviderModel(e.target.value)}>
                            <option value="gemini-3.8-flash">gemini-3.8-flash</option>
                            <option value="gemini-3.5-flash-lite">gemini-3.5-flash-lite</option>
                            <option value="gemini-3.6-flash">gemini-3.6-flash</option>
                            <option value="gemini-3.1-flash-lite">gemini-3.1-flash-lite</option>
                        </select></label>}<label>Dataset<select required value={expDataset}
                                                                onChange={e => setExpDataset(e.target.value)}>
                        <option value="">Select…</option>
                        {datasets.map(d => <option key={d.id} value={d.id}>{d.name} · {d.version}</option>)}
                    </select></label>
                    <button className="button"
                            disabled={expBusy}>{expBusy ? 'Registering…' : 'Register experiment'}</button>
                </form>
            </section>
        </div>
        <section className="card"><h2>Assign document to dataset</h2>
            <div className="muted" style={{marginBottom: 12}}>Assign only documents that are PARSED, marked INCLUDED,
                and have REVIEWED or APPROVED ground truth. Template families are kept within one split to prevent
                leakage.
            </div>
            <form className="form" onSubmit={assignDocument}>
                <div className="two"><label>Dataset<select value={selectedDataset}
                                                           onChange={e => setSelectedDataset(e.target.value)}>
                    <option value="">Select…</option>
                    {datasets.map(d => <option key={d.id} value={d.id}>{d.name} · {d.version}</option>)}
                </select></label><label>Split<select value={split} onChange={e => setSplit(e.target.value)}>
                    <option>DEVELOPMENT</option>
                    <option>VALIDATION</option>
                    <option>TEST</option>
                </select></label></div>
                <label>Document<select value={selectedDoc} onChange={e => setSelectedDoc(e.target.value)}>
                    <option value="">Select…</option>
                    {docs.map(d => <option key={d.id} value={d.id}>{d.original_filename}</option>)}</select></label>
                <button className="button"
                        disabled={assignBusy}>{assignBusy ? 'Assigning…' : 'Assign document'}</button>
            </form>
        </section>
        {readiness && <section className="card">
            <div className="sectionRow">
                <div><h2>Classification readiness</h2>
                    <div className="muted">Validation
                        baseline: <b>{readiness.ready_for_validation_baseline ? 'READY' : 'NOT READY'}</b></div>
                </div>
                <div className="actionRow">
                    <button className="smallButton secondary" disabled={reprocessBusy}
                            onClick={reprocessDataset}>{reprocessBusy ? 'Starting…' : 'Reprocess dataset'}</button>
                    <span className="status">{selectedDataset}</span></div>
            </div>
            <table className="table">
                <thead>
                <tr>
                    <th>Split</th>
                    <th>Total</th>
                    <th>Ready</th>
                    <th>Classes</th>
                    <th>Draft GT</th>
                    <th>Missing GT</th>
                    <th>Missing meta</th>
                    <th>Not included</th>
                    <th>Unparsed</th>
                </tr>
                </thead>
                <tbody>{['DEVELOPMENT', 'VALIDATION', 'TEST'].map(k => {
                    const s = readiness.splits[k];
                    return <tr key={k}>
                        <td>{k}</td>
                        <td>{s?.total || 0}</td>
                        <td>{s?.ready || 0}</td>
                        <td>{Object.entries(s?.by_class || {}).map(([c, n]) => `${c}:${n}`).join(' · ') || '—'}</td>
                        <td>{s?.draft_ground_truth || 0}</td>
                        <td>{s?.missing_ground_truth || 0}</td>
                        <td>{s?.missing_research_metadata || 0}</td>
                        <td>{s?.not_included || 0}</td>
                        <td>{s?.unparsed || 0}</td>
                    </tr>
                })}</tbody>
            </table>
            {readiness.template_leakage?.length > 0 && <div className="warning"><b>Template leakage
                detected.</b> {readiness.template_leakage.map(x => `${x.template_family}: ${x.splits}`).join(' · ')}
            </div>}</section>}
        {extractionReadiness && <section className="card">
            <div className="sectionRow">
                <div><h2>Extraction readiness / benchmark audit</h2>
                    <div className="muted">Benchmark: <b>{extractionReadiness.benchmark_name}</b> ·
                        status: <b>{extractionBenchmark ? 'FROZEN' : extractionReadiness.ready_for_extraction_benchmark ? 'READY TO FREEZE' : 'REVIEW NEEDED'}</b>
                    </div>
                </div>
                <div className="actionRow">{extractionBenchmark ? <span
                        className="status">FROZEN · {new Date(extractionBenchmark.frozen_at).toLocaleString()}</span> :
                    <button className="smallButton"
                            disabled={!extractionReadiness.ready_for_extraction_benchmark || freezeBusy}
                            onClick={freezeExtractionBenchmark}>{freezeBusy ? 'Freezing…' : 'Freeze extraction benchmark'}</button>}<span
                    className="status">{extractionReadiness.dataset_name} · {extractionReadiness.dataset_version}</span>
                </div>
            </div>
            <div className="metricGrid">
                <div><span>Dataset documents</span><b>{extractionReadiness.quality.dataset_documents}</b></div>
                <div>
                    <span>Primary extraction docs</span><b>{extractionReadiness.quality.primary_extraction_documents}</b>
                </div>
                <div>
                    <span>{extractionBenchmark ? 'Frozen ground-truth rows' : 'Scorable present rows'}</span><b>{extractionBenchmark?.ground_truth_row_count ?? extractionReadiness.quality.present_field_rows}</b>
                </div>
                <div>
                    <span>Explicit absent rows</span><b>{extractionBenchmark?.absent_count ?? extractionReadiness.quality.explicit_absent_field_rows}</b>
                </div>
                <div>
                    <span>Template placeholders</span><b>{extractionBenchmark?.template_placeholder_count ?? extractionReadiness.quality.template_placeholder_rows}</b>
                </div>
            </div>
            {extractionBenchmark && <div className="notice" style={{marginTop: 12}}><b>Immutable benchmark
                snapshot:</b> {extractionBenchmark.name}-{extractionBenchmark.version} · {extractionBenchmark.document_count} documents
                · {extractionBenchmark.field_definition_count} field definitions
                · {extractionBenchmark.present_count} PRESENT · {extractionBenchmark.absent_count} ABSENT
                · {extractionBenchmark.template_placeholder_count} TEMPLATE_PLACEHOLDER. Changes now require a new
                benchmark version.</div>}
            <h3>Class coverage and candidate benchmark tiers</h3>
            <table className="table">
                <thead>
                <tr>
                    <th>Class</th>
                    <th>Scope</th>
                    <th>Docs</th>
                    <th>DEV</th>
                    <th>VAL</th>
                    <th>TEST</th>
                    <th>Fields</th>
                    <th>Core</th>
                    <th>Extended</th>
                    <th>Rare</th>
                </tr>
                </thead>
                <tbody>{extractionReadiness.classes.map(c => <tr key={c.document_type}>
                    <td>{c.document_type}</td>
                    <td><span className="status">{c.scope.replaceAll('_', ' ')}</span></td>
                    <td>{c.total_docs}</td>
                    <td>{c.splits.DEVELOPMENT || 0}</td>
                    <td>{c.splits.VALIDATION || 0}</td>
                    <td>{c.splits.TEST || 0}</td>
                    <td>{c.field_count}</td>
                    <td>{c.core_fields}</td>
                    <td>{c.extended_fields}</td>
                    <td>{c.rare_fields}</td>
                </tr>)}</tbody>
            </table>
            <h3>Quality checks</h3>
            <table className="table">
                <thead>
                <tr>
                    <th>Check</th>
                    <th>Count</th>
                    <th>Interpretation</th>
                </tr>
                </thead>
                <tbody>
                <tr>
                    <td>Missing ground truth</td>
                    <td>{extractionReadiness.quality.missing_ground_truth}</td>
                    <td>Must be 0</td>
                </tr>
                <tr>
                    <td>Unreviewed ground truth</td>
                    <td>{extractionReadiness.quality.unreviewed_ground_truth}</td>
                    <td>Must be 0</td>
                </tr>
                <tr>
                    <td>Primary docs without field rows</td>
                    <td>{extractionReadiness.quality.primary_documents_without_fields}</td>
                    <td>Must be 0</td>
                </tr>
                <tr>
                    <td>Canonical-name conflicts</td>
                    <td>{extractionReadiness.quality.canonical_name_conflicts}</td>
                    <td>Must be 0 before freeze</td>
                </tr>
                <tr>
                    <td>Present rows missing page evidence</td>
                    <td>{extractionReadiness.quality.present_rows_missing_page_evidence}</td>
                    <td>Review for provenance-sensitive metrics</td>
                </tr>
                <tr>
                    <td>Template placeholder rows</td>
                    <td>{extractionReadiness.quality.template_placeholder_rows}</td>
                    <td>{extractionBenchmark ? 'Frozen as TEMPLATE_PLACEHOLDER after manual verification' : 'Manually verified; excluded from populated-value support and value accuracy'}</td>
                </tr>
                <tr>
                    <td>Normalized present, raw missing</td>
                    <td>{extractionReadiness.quality.normalized_present_raw_missing}</td>
                    <td>Review for annotation consistency</td>
                </tr>
                </tbody>
            </table>
            {extractionReadiness.warnings?.map((w, i) => <div className="warning" key={i}>{w}</div>)}
            {extractionReadiness.name_conflicts?.length > 0 && <div className="warning"><b>Canonical field-name
                conflicts:</b> {extractionReadiness.name_conflicts.map(x => `${x.document_type}: ${x.field_names.join(' / ')}`).join(' · ')}
            </div>}
            <div className="sectionRow" style={{marginTop: 20}}>
                <div><h3 style={{margin: 0}}>Field inventory</h3>
                    <div className="muted">Tier support counts only real populated values with normalized ground truth.
                        Template placeholders are tracked separately and do not contribute to CORE/EXTENDED support.
                    </div>
                </div>
                <label style={{minWidth: 220}}>Class<select value={auditClass}
                                                            onChange={e => setAuditClass(e.target.value)}>{extractionReadiness.classes.map(c =>
                    <option key={c.document_type} value={c.document_type}>{c.document_type}</option>)}</select></label>
            </div>
            <table className="table">
                <thead>
                <tr>
                    <th>Field</th>
                    <th>Tier</th>
                    <th>Present / class</th>
                    <th>Rate</th>
                    <th>DEV</th>
                    <th>VAL</th>
                    <th>TEST</th>
                    <th>Raw</th>
                    <th>Normalized</th>
                    <th>Page evidence</th>
                </tr>
                </thead>
                <tbody>{extractionReadiness.fields.filter(f => f.document_type === auditClass).map(f => <tr
                    key={`${f.document_type}:${f.field_name}`}>
                    <td>{f.field_name}</td>
                    <td><span className="status">{f.tier}</span></td>
                    <td>{f.present_docs} / {extractionReadiness.classes.find(c => c.document_type === f.document_type)?.total_docs || 0}</td>
                    <td>{pct(f.presence_rate)}</td>
                    <td>{f.development_present}</td>
                    <td>{f.validation_present}</td>
                    <td>{f.test_present}</td>
                    <td>{f.raw_value_count}</td>
                    <td>{f.normalized_value_count}</td>
                    <td>{f.page_evidence_count}</td>
                </tr>)}</tbody>
            </table>
            <div className="muted" style={{marginTop: 12}}><b>Tier
                rules.</b> CORE: {extractionReadiness.tier_criteria.CORE} EXTENDED: {extractionReadiness.tier_criteria.EXTENDED} RARE: {extractionReadiness.tier_criteria.RARE}
            </div>
        </section>}

        <section className="card"><h2>{selectedDataset ? 'Documents in selected dataset' : 'Dataset documents'}</h2>
            <table className="table">
                <thead>
                <tr>
                    <th>Filename</th>
                    <th>Split</th>
                    <th>Class</th>
                    <th>Corpus source</th>
                    <th>Organization</th>
                    <th>Template family</th>
                    <th>Status</th>
                </tr>
                </thead>
                <tbody>{datasetDocs.map(d => <tr key={d.document_id}>
                    <td><a className="link" href={`/documents/${d.document_id}`}>{d.original_filename}</a></td>
                    <td><span className="status">{d.split}</span></td>
                    <td>{d.document_type || '—'}</td>
                    <td>{d.corpus_source?.replaceAll('_', ' ') || '—'}</td>
                    <td>{d.source_organization || '—'}</td>
                    <td>{d.template_family || '—'}</td>
                    <td>{d.inclusion_status || d.processing_status}</td>
                </tr>)}{!datasetDocs.length && <tr>
                    <td colSpan={7} className="muted">No documents assigned to this dataset yet.</td>
                </tr>}</tbody>
            </table>
        </section>
        <section className="card"><h2>Datasets</h2>
            <table className="table">
                <thead>
                <tr>
                    <th>Name</th>
                    <th>Version</th>
                    <th>Documents</th>
                    <th>Description</th>
                </tr>
                </thead>
                <tbody>{datasets.map(d => <tr key={d.id}>
                    <td>{d.name}</td>
                    <td>{d.version}</td>
                    <td>{d.document_count}</td>
                    <td>{d.description || '—'}</td>
                </tr>)}{!datasets.length && <tr>
                    <td colSpan={4} className="muted">No datasets yet.</td>
                </tr>}</tbody>
            </table>
        </section>
        <section className="card"><h2>Experiments</h2>
            <table className="table">
                <thead>
                <tr>
                    <th>Name</th>
                    <th>Pipeline</th>
                    <th>Model</th>
                    <th>Status</th>
                    <th>Actions</th>
                </tr>
                </thead>
                <tbody>{experiments.map(x => {
                    const p = progress[x.id];
                    const efp = extractionFinalProgress[x.id];
                    const mm = x.pipeline_name === 'multimodal_zero_shot';
                    const mmx = x.pipeline_name === 'multimodal_extraction';
                    const ex = ['text_rule_extraction', 'layout_rule_extraction', 'multimodal_extraction'].includes(x.pipeline_name);
                    return <tr key={x.id}>
                        <td>{x.name}</td>
                        <td>{x.pipeline_name} · {x.pipeline_version}</td>
                        <td>{x.model_name || '—'}</td>
                        <td><span className="status">{x.status}</span>{(mm || mmx) && p && <div className="muted"
                                                                                                style={{
                                                                                                    marginTop: 6,
                                                                                                    fontSize: 12
                                                                                                }}>{p.evaluation_split && <>{p.evaluation_split} · </>}{p.completed}/{p.total} complete
                            · {p.processing} processing · {p.pending} pending · {p.rate_limited || 0} quota-waiting
                            · {p.retry_scheduled || 0} retry-waiting · {p.deferred_provider || 0} provider-deferred
                            · {p.failed} failed{(p.cancelled || 0) > 0 && <> · {p.cancelled} cancelled</>}{p.status === 'WAITING_FOR_PROVIDER' && p.provider_next_retry_at && <> ·
                                provider cooldown {p.provider_pause_count || 1} ·
                                resumes {new Date(p.provider_next_retry_at).toLocaleString()}</>}{['WAITING_FOR_QUOTA', 'WAITING_FOR_RETRY'].includes(p.status) && p.jobs.find(j => j.next_retry_at)?.next_retry_at && <> ·
                                resumes {new Date(p.jobs.find(j => j.next_retry_at)!.next_retry_at!).toLocaleString()}</>}</div>}{mmx && efp &&
                            <div className="muted" style={{marginTop: 6, fontSize: 12}}><b>Final
                                TEST:</b> {efp.status} · {efp.completed}/{efp.total} complete
                                · {efp.processing} processing · {efp.pending} pending
                                · {efp.rate_limited || 0} quota-waiting · {efp.retry_scheduled || 0} retry-waiting
                                · {efp.failed} failed</div>}</td>
                        <td>
                            <div className="actionRow">
                                <button className="smallButton"
                                        disabled={runBusy === x.id || x.status === 'QUEUED' || x.status === 'RUNNING' || ['WAITING_FOR_QUOTA', 'WAITING_FOR_RETRY', 'WAITING_FOR_PROVIDER'].includes(x.status) || ((mm || mmx) && ['COMPLETED', 'STOPPED'].includes(x.status)) || (ex && x.status === 'COMPLETED')}
                                        onClick={() => runExperiment(x)}>{runBusy === x.id ? 'Starting…' : (mm || mmx) && x.status === 'WAITING_FOR_QUOTA' ? 'Waiting for quota…' : (mm || mmx) && x.status === 'WAITING_FOR_RETRY' ? 'Waiting to retry…' : (mm || mmx) && x.status === 'WAITING_FOR_PROVIDER' ? 'Provider cooling down…' : (mm || mmx) && ['QUEUED', 'RUNNING'].includes(x.status) ? 'Running…' : (mm || mmx) && x.status === 'COMPLETED' ? 'Validation complete' : (mm || mmx) && x.status === 'STOPPED' ? 'Stopped' : ex && x.status === 'COMPLETED' ? 'Validation complete' : 'Run validation'}</button>
                                {mm && x.status === 'PARTIAL_FAILURE' &&
                                    <button className="smallButton secondary" disabled={runBusy === x.id}
                                            onClick={() => retryMultimodal(x)}>Retry
                                        failed</button>}{mm && ['WAITING_FOR_QUOTA', 'WAITING_FOR_PROVIDER', 'WAITING_FOR_RETRY'].includes(x.status) &&
                                <button className="smallButton secondary" disabled={runBusy === x.id}
                                        onClick={() => resetMultimodalProviderSession(x)}>Reset for new API
                                    key</button>}{mm && ['WAITING_FOR_QUOTA', 'WAITING_FOR_PROVIDER', 'WAITING_FOR_RETRY', 'PARTIAL_FAILURE'].includes(x.status) &&
                                <button className="smallButton secondary" disabled={runBusy === x.id}
                                        onClick={() => stopMultimodal(x)}>Stop
                                    experiment</button>}{mm && x.model_name === 'Gemini 3.5 Flash-Lite' && x.status === 'COMPLETED' && !finalTestDone[x.id] &&
                                <button className="smallButton" disabled={runBusy === x.id}
                                        onClick={() => runFinalTest(x)}>Run final
                                    TEST</button>}{mm && finalTestDone[x.id] &&
                                <button className="smallButton secondary" onClick={() => viewFinalTestResults(x)}>Final
                                    TEST
                                    results</button>}{mmx && x.pipeline_version === 'v2' && x.status === 'COMPLETED' && !efp &&
                                <button className="smallButton" disabled={runBusy === x.id}
                                        onClick={() => runExtractionFinalTest(x)}>Run final
                                    TEST</button>}{mmx && x.pipeline_version === 'v2' && efp?.status === 'FAILED' && efp.completed === efp.total && efp.total > 0 &&
                                <button className="smallButton" disabled={runBusy === x.id}
                                        onClick={() => finalizeExtractionFinalTest(x)}>{runBusy === x.id ? 'Finalizing…' : 'Finalize stored TEST results'}</button>}{mmx && x.pipeline_version === 'v2' && efp && efp.status !== 'COMPLETED' && efp.status !== 'FAILED' &&
                                <button className="smallButton secondary" disabled>Final
                                    TEST {efp.status.toLowerCase().replaceAll('_', ' ')}…</button>}{mmx && x.pipeline_version === 'v2' && efp?.status === 'FAILED' && !(efp.completed === efp.total && efp.total > 0) &&
                                <button className="smallButton secondary" disabled>Final TEST
                                    failed…</button>}{mmx && x.pipeline_version === 'v2' && efp?.status === 'COMPLETED' &&
                                <button className="smallButton secondary"
                                        onClick={() => viewExtractionFinalTestResults(x)}>Final TEST
                                    results</button>}{ex ?
                                <button className="smallButton secondary" disabled={x.status !== 'COMPLETED'}
                                        onClick={() => viewExtractionResults(x)}>Extraction results</button> :
                                <button className="smallButton secondary" disabled={mm && x.status !== 'COMPLETED'}
                                        onClick={() => viewResults(x)}>Validation results</button>}</div>
                        </td>
                    </tr>
                })}{!experiments.length && <tr>
                    <td colSpan={5} className="muted">No experiments yet.</td>
                </tr>}</tbody>
            </table>
        </section>
        {extractionResults && <section className="card"><h2>{extractionResultsName} · Extraction results</h2>
            <div className="metricGrid">
                <div><span>Presence F1</span><b>{pct(extractionResults.metrics.presence_f1)}</b></div>
                <div>
                    <span>Normalized value accuracy</span><b>{pct(extractionResults.metrics.normalized_value_accuracy)}</b>
                </div>
                <div><span>Field exact accuracy</span><b>{pct(extractionResults.metrics.field_exact_accuracy)}</b></div>
                <div>
                    <span>All CORE fields correct</span><b>{pct(extractionResults.metrics.all_core_fields_correct_rate)}</b>
                </div>
            </div>
            <p className="muted">Evaluation: {extractionResults.metrics.documents} {extractionResults.evaluation_split} primary
                documents · {extractionResults.metrics.scorable_rows} frozen CORE field rows
                · {extractionResults.evaluation_split === 'TEST' ? 'Final held-out TEST · locked; no further tuning from these results.' : 'TEST untouched.'}</p>
            <h3>Field predictions</h3>
            <table className="table">
                <thead>
                <tr>
                    <th>Class</th>
                    <th>Field</th>
                    <th>Actual state</th>
                    <th>Predicted state</th>
                    <th>Actual</th>
                    <th>Predicted</th>
                    <th>Correct</th>
                </tr>
                </thead>
                <tbody>{extractionResults.predictions.map((p, i) => <tr key={`${p.document_id}:${p.field_name}:${i}`}>
                    <td>{p.document_type}</td>
                    <td>{p.field_name}</td>
                    <td>{p.actual_state}</td>
                    <td>{p.predicted_state}</td>
                    <td>{p.actual_value || '—'}</td>
                    <td>{p.predicted_value || '—'}</td>
                    <td>{p.field_correct ? '✓' : '✕'}</td>
                </tr>)}</tbody>
            </table>
        </section>}
        {results && <section className="card"><h2>{resultsName} · Results</h2>
            <div className="metricGrid">
                <div><span>Accuracy</span><b>{pct(results.metrics.accuracy)}</b></div>
                <div><span>Macro precision</span><b>{pct(results.metrics.macro_precision)}</b></div>
                <div><span>Macro recall</span><b>{pct(results.metrics.macro_recall)}</b></div>
                <div><span>Macro F1</span><b>{pct(results.metrics.macro_f1)}</b></div>
            </div>
            <p className="muted">{results.training_sample_count === 0 ? 'Zero-shot: no DEVELOPMENT documents used for model fitting' : `Training: ${results.training_sample_count} DEVELOPMENT documents`} ·
                Evaluation: {results.evaluation_sample_count} {results.evaluation_split} documents</p><h3>Per-class
                metrics</h3>
            <table className="table">
                <thead>
                <tr>
                    <th>Class</th>
                    <th>Precision</th>
                    <th>Recall</th>
                    <th>F1</th>
                    <th>Support</th>
                </tr>
                </thead>
                <tbody>{results.label_order.map(label => {
                    const m = results.per_class[label] || {precision: 0, recall: 0, f1: 0, support: 0};
                    return <tr key={label}>
                        <td>{label}</td>
                        <td>{pct(m.precision)}</td>
                        <td>{pct(m.recall)}</td>
                        <td>{pct(m.f1)}</td>
                        <td>{m.support}</td>
                    </tr>
                })}</tbody>
            </table>
            <h3>Confusion matrix</h3>
            <div className="matrixWrap">
                <table className="matrix">
                    <thead>
                    <tr>
                        <th>Actual ↓ / Predicted →</th>
                        {results.label_order.map(l => <th key={l}>{l}</th>)}</tr>
                    </thead>
                    <tbody>{results.label_order.map((label, i) => <tr key={label}>
                        <th>{label}</th>
                        {results.confusion_matrix[i]?.map((n, j) => <td key={j}>{n}</td>)}</tr>)}</tbody>
                </table>
            </div>
            <h3>Predictions</h3>
            <table className="table">
                <thead>
                <tr>
                    <th>Document</th>
                    <th>Actual</th>
                    <th>Predicted</th>
                    <th>Confidence</th>
                    <th>Correct</th>
                </tr>
                </thead>
                <tbody>{results.predictions.map(p => <tr key={p.document_id}>
                    <td><a className="link" href={`/documents/${p.document_id}`}>{p.filename}</a></td>
                    <td>{p.actual_class}</td>
                    <td>{p.predicted_class}</td>
                    <td>{pct(p.confidence)}</td>
                    <td>{p.correct ? '✓' : '✕'}</td>
                </tr>)}</tbody>
            </table>
        </section>}
    </main>
}
