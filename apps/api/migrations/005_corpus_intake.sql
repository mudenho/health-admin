CREATE TABLE IF NOT EXISTS document_research_metadata (
    document_id CHAR(36) PRIMARY KEY,
    corpus_source ENUM('PUBLIC_SAMPLE','SYNTHETIC','DEIDENTIFIED_RESEARCH','OTHER') NOT NULL DEFAULT 'PUBLIC_SAMPLE',
    source_organization VARCHAR(255) NULL,
    source_url TEXT NULL,
    template_family VARCHAR(255) NULL,
    rights_notes TEXT NULL,
    inclusion_status ENUM('CANDIDATE','INCLUDED','EXCLUDED') NOT NULL DEFAULT 'CANDIDATE',
    exclusion_reason TEXT NULL,
    research_notes TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    INDEX idx_drm_source (corpus_source),
    INDEX idx_drm_inclusion (inclusion_status),
    INDEX idx_drm_template (template_family),
    CONSTRAINT fk_drm_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);
