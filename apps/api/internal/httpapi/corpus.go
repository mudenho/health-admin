package httpapi

import (
	"database/sql"
	"strings"

	"github.com/gin-gonic/gin"
)

type researchMetadataInput struct {
	CorpusSource       string `json:"corpus_source" binding:"required"`
	SourceOrganization string `json:"source_organization"`
	SourceURL          string `json:"source_url"`
	TemplateFamily     string `json:"template_family"`
	RightsNotes        string `json:"rights_notes"`
	InclusionStatus    string `json:"inclusion_status" binding:"required"`
	ExclusionReason    string `json:"exclusion_reason"`
	ResearchNotes      string `json:"research_notes"`
}

func validCorpusSource(v string) bool {
	switch v {
	case "PUBLIC_SAMPLE", "SYNTHETIC", "DEIDENTIFIED_RESEARCH", "OTHER":
		return true
	}
	return false
}

func validInclusionStatus(v string) bool {
	switch v {
	case "CANDIDATE", "INCLUDED", "EXCLUDED":
		return true
	}
	return false
}

func (s *Server) getResearchMetadata(c *gin.Context) {
	docID := c.Param("id")
	if _, err := s.fetchDocument(c, docID); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}

	var source, org, url, family, rights, inclusion, exclusion, notes string
	err := s.db.QueryRowContext(c, `SELECT corpus_source,COALESCE(source_organization,''),COALESCE(source_url,''),COALESCE(template_family,''),COALESCE(rights_notes,''),inclusion_status,COALESCE(exclusion_reason,''),COALESCE(research_notes,'') FROM document_research_metadata WHERE document_id=?`, docID).
		Scan(&source, &org, &url, &family, &rights, &inclusion, &exclusion, &notes)
	if err == sql.ErrNoRows {
		c.JSON(200, gin.H{"exists": false, "document_id": docID, "corpus_source": "PUBLIC_SAMPLE", "inclusion_status": "CANDIDATE"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	c.JSON(200, gin.H{
		"exists": true, "document_id": docID, "corpus_source": source,
		"source_organization": org, "source_url": url, "template_family": family,
		"rights_notes": rights, "inclusion_status": inclusion,
		"exclusion_reason": exclusion, "research_notes": notes,
	})
}

func (s *Server) upsertResearchMetadata(c *gin.Context) {
	docID := c.Param("id")
	if _, err := s.fetchDocument(c, docID); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}

	var in researchMetadataInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid research metadata"})
		return
	}
	in.CorpusSource = strings.TrimSpace(in.CorpusSource)
	in.InclusionStatus = strings.TrimSpace(in.InclusionStatus)
	if !validCorpusSource(in.CorpusSource) {
		c.JSON(400, gin.H{"error": "corpus_source must be PUBLIC_SAMPLE, SYNTHETIC, DEIDENTIFIED_RESEARCH, or OTHER"})
		return
	}
	if !validInclusionStatus(in.InclusionStatus) {
		c.JSON(400, gin.H{"error": "inclusion_status must be CANDIDATE, INCLUDED, or EXCLUDED"})
		return
	}
	if in.InclusionStatus == "EXCLUDED" && strings.TrimSpace(in.ExclusionReason) == "" {
		c.JSON(400, gin.H{"error": "exclusion_reason is required when a document is EXCLUDED"})
		return
	}

	_, err := s.db.ExecContext(c, `INSERT INTO document_research_metadata
        (document_id,corpus_source,source_organization,source_url,template_family,rights_notes,inclusion_status,exclusion_reason,research_notes)
        VALUES (?,?,?,?,?,?,?,?,?)
        ON DUPLICATE KEY UPDATE corpus_source=VALUES(corpus_source),source_organization=VALUES(source_organization),source_url=VALUES(source_url),template_family=VALUES(template_family),rights_notes=VALUES(rights_notes),inclusion_status=VALUES(inclusion_status),exclusion_reason=VALUES(exclusion_reason),research_notes=VALUES(research_notes)`,
		docID, in.CorpusSource, nullString(in.SourceOrganization), nullString(in.SourceURL), nullString(in.TemplateFamily), nullString(in.RightsNotes), in.InclusionStatus, nullString(in.ExclusionReason), nullString(in.ResearchNotes))
	if err != nil {
		c.JSON(500, gin.H{"error": "research metadata persistence failed"})
		return
	}
	s.getResearchMetadata(c)
}
