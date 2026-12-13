package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"health-admin/apps/api/internal/config"
	"health-admin/apps/api/internal/intelligence"
	"health-admin/apps/api/internal/models"
	"health-admin/apps/api/internal/storage"
)

type Server struct {
	db    *sql.DB
	store *storage.Store
	intel *intelligence.Client
	cfg   config.Config
}

func New(db *sql.DB, store *storage.Store, intel *intelligence.Client, cfg config.Config) *Server {
	s := &Server{db: db, store: store, intel: intel, cfg: cfg}
	go s.resumeMultimodalExperiments()
	go s.runMultimodalScheduler()
	go s.resumeMultimodalExtractionExperiments()
	go s.resumeExtractionFinalTests()
	go s.runMultimodalExtractionScheduler()
	go s.resumeReconciliationE2ERuns()
	go s.runReconciliationE2EScheduler()
	return s
}

func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" && originAllowed(origin, s.cfg.CORSAllowedOrigins) {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type,Authorization")
		if c.Request.Method == http.MethodOptions {
			if origin != "" && !originAllowed(origin, s.cfg.CORSAllowedOrigins) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})
	r.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	v1 := r.Group("/api/v1")
	v1.POST("/auth/register", s.register)
	v1.POST("/auth/login", s.login)
	v1.Use(s.authMiddleware(s.cfg.RequireAuth))
	v1.POST("/documents", s.uploadDocument)
	v1.GET("/documents", s.listDocuments)
	v1.GET("/documents/:id", s.getDocument)
	v1.GET("/documents/:id/file", s.streamDocument)
	v1.GET("/documents/:id/content", s.getDocumentContent)
	v1.GET("/documents/:id/layout", s.getDocumentLayout)
	v1.POST("/documents/:id/reprocess", s.reprocessDocument)
	v1.POST("/datasets/:id/reprocess", s.reprocessDataset)
	v1.DELETE("/documents/:id", s.deleteDocument)
	v1.GET("/documents/:id/ground-truth", s.getGroundTruth)
	v1.PUT("/documents/:id/ground-truth", s.upsertGroundTruth)
	v1.GET("/documents/:id/research-metadata", s.getResearchMetadata)
	v1.PUT("/documents/:id/research-metadata", s.upsertResearchMetadata)
	v1.GET("/documents/:id/processing-runs", s.listProcessingRuns)
	v1.POST("/datasets", s.createDataset)
	v1.GET("/datasets", s.listDatasets)
	v1.GET("/datasets/:id/documents", s.listDatasetDocuments)
	v1.POST("/datasets/:id/documents/:document_id", s.assignDocumentToDataset)
	v1.GET("/datasets/:id/classification-readiness", s.validateDatasetForClassification)
	v1.GET("/datasets/:id/extraction-readiness", s.getExtractionReadiness)
	v1.GET("/datasets/:id/extraction-benchmark", s.getFrozenExtractionBenchmark)
	v1.POST("/datasets/:id/extraction-benchmark/freeze", s.freezeExtractionBenchmark)
	v1.POST("/experiments", s.createExperiment)
	v1.GET("/experiments", s.listExperiments)
	v1.PATCH("/experiments/:id", s.updateExperiment)
	v1.POST("/datasets/:id/register-exp004", s.registerExp004Preset)
	v1.POST("/datasets/:id/register-exp005", s.registerExp005Preset)
	v1.POST("/datasets/:id/register-exp006", s.registerExp006Preset)
	v1.POST("/datasets/:id/register-exp006b", s.registerExp006BPreset)
	v1.POST("/experiments/:id/run-text-extraction-baseline", s.runTextExtractionBaselineExperiment)
	v1.POST("/experiments/:id/run-layout-extraction-baseline", s.runLayoutExtractionBaselineExperiment)
	v1.POST("/experiments/:id/run-multimodal-extraction", s.runMultimodalExtractionExperiment)
	v1.GET("/experiments/:id/multimodal-extraction-progress", s.getMultimodalExtractionProgress)
	v1.POST("/experiments/:id/run-extraction-final-test", s.runExtractionFinalTest)
	v1.GET("/experiments/:id/extraction-final-test-progress", s.getExtractionFinalTestProgress)
	v1.GET("/experiments/:id/extraction-final-test-results", s.getExtractionFinalTestResults)
	v1.POST("/experiments/:id/finalize-extraction-final-test", s.finalizeExtractionFinalTestFromStoredJobs)
	v1.GET("/experiments/:id/extraction-results", s.getExtractionExperimentResults)
	v1.POST("/experiments/:id/run-text-baseline", s.runTextBaselineExperiment)
	v1.POST("/experiments/:id/run-layout-baseline", s.runLayoutBaselineExperiment)
	v1.POST("/experiments/:id/run-multimodal", s.runMultimodalExperiment)
	v1.POST("/experiments/:id/run-final-test", s.runFinalTestExperiment)
	v1.GET("/experiments/:id/final-test-results", s.getFinalTestResults)
	v1.GET("/experiments/:id/multimodal-progress", s.getMultimodalProgress)
	v1.POST("/experiments/:id/retry-multimodal", s.retryMultimodalFailures)
	v1.POST("/experiments/:id/reset-multimodal-provider-session", s.resetMultimodalProviderSession)
	v1.POST("/experiments/:id/stop-multimodal", s.stopMultimodalExperiment)
	v1.GET("/experiments/:id/classification-results", s.getClassificationExperimentResults)
	v1.POST("/extraction-results", s.createExtractionResults)
	v1.GET("/extraction-results", s.listExtractionResults)
	v1.GET("/reconciliation/schema", s.getReconciliationCanonicalSchema)
	v1.GET("/reconciliation/freeze", s.getReconciliationMethodFreeze)
	v1.GET("/reconciliation/candidates", s.listReconciliationCandidates)
	v1.GET("/reconciliation/pair-candidates", s.rankReconciliationCandidates)
	v1.POST("/reconciliations", s.createReconciliation)
	v1.GET("/reconciliations", s.listReconciliations)
	v1.GET("/reconciliations/:id", s.getReconciliation)
	v1.GET("/reconciliation-benchmarks", s.listReconciliationBenchmarks)
	v1.GET("/reconciliation-benchmarks/:id", s.getReconciliationBenchmark)
	v1.POST("/reconciliation-benchmarks/:id/run", s.runReconciliationBenchmark)
	v1.GET("/reconciliation-e2e-benchmarks", s.listReconciliationE2EBenchmarks)
	v1.GET("/reconciliation-e2e-benchmarks/:id", s.getReconciliationE2EBenchmark)
	v1.GET("/reconciliation-e2e-benchmarks/:id/documents/:document_key/file", s.getReconciliationE2EFixturePDF)
	v1.POST("/reconciliation-e2e-benchmarks/:id/run", s.runReconciliationE2EBenchmark)
	v1.POST("/reconciliation-e2e-benchmarks/:id/reuse-upstream", s.reuseReconciliationE2EUpstreamOutputs)
	v1.GET("/reconciliation-e2e-runs/:id/progress", s.getReconciliationE2EProgress)
	v1.GET("/reconciliation-e2e-runs/:id/results", s.getReconciliationE2EResults)
	v1.GET("/explanation-benchmarks", s.listExplanationBenchmarks)
	v1.GET("/explanation-benchmarks/:id", s.getExplanationBenchmark)
	v1.POST("/explanation-benchmarks/:id/run", s.runExplanationBenchmark)
	v1.POST("/explanation-benchmarks/:id/select-method", s.selectExplanationMethod)
	v1.GET("/explanation-runs", s.listExplanationRuns)
	v1.GET("/explanation-runs/:id", s.getExplanationRun)
	v1.PUT("/explanation-results/:id/review", s.reviewExplanationResult)
	v1.GET("/reconciliations/:id/plain-language-explanation", s.getReconciliationPlainLanguageExplanation)
	v1.GET("/reconciliation-e2e-runs/:id/scenarios/:scenario_key/plain-language-explanation", s.getReconciliationE2EScenarioPlainLanguageExplanation)
	v1.POST("/reconciliation-e2e-runs/:id/scenarios/:scenario_key/plain-language-explanation", s.getReconciliationE2EScenarioPlainLanguageExplanation)
	return r
}

func originAllowed(origin string, allowed []string) bool {
	for _, candidate := range allowed {
		if origin == candidate {
			return true
		}
	}
	return false
}

func (s *Server) uploadDocument(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxUploadBytes)
	f, hdr, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(400, gin.H{"error": "file is required or exceeds upload limit"})
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if http.DetectContentType(head) != "application/pdf" || !strings.HasPrefix(string(head), "%PDF-") {
		c.JSON(400, gin.H{"error": "only valid PDF files are accepted"})
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		c.JSON(500, gin.H{"error": "unable to read upload"})
		return
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		c.JSON(500, gin.H{"error": "unable to hash upload"})
		return
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		c.JSON(500, gin.H{"error": "unable to reset upload"})
		return
	}
	id := uuid.NewString()
	key := fmt.Sprintf("documents/%s/%s", id, filepath.Base(hdr.Filename))
	if err := s.store.Put(c, key, "application/pdf", f, hdr.Size); err != nil {
		c.JSON(500, gin.H{"error": "object storage failed"})
		return
	}
	userID := userIDFromContext(c)
	_, err = s.db.ExecContext(c, `INSERT INTO documents (id, user_id, original_filename, storage_key, mime_type, file_size, sha256) VALUES (?,?,?,?,?,?,?)`, id, nullString(userID), hdr.Filename, key, "application/pdf", hdr.Size, sum)
	if err != nil {
		_ = s.store.Remove(c, key)
		c.JSON(500, gin.H{"error": "database insert failed"})
		return
	}
	doc, _ := s.fetchDocument(c, id)
	go s.processDocument(context.Background(), doc)
	c.JSON(201, doc)
}

func (s *Server) listDocuments(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT id,original_filename,storage_key,mime_type,file_size,sha256,page_count,source_type,processing_status,error_message,created_at,updated_at FROM documents ORDER BY created_at DESC`)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	docs := []models.Document{}
	for rows.Next() {
		var d models.Document
		if err := rows.Scan(&d.ID, &d.OriginalFilename, &d.StorageKey, &d.MimeType, &d.FileSize, &d.SHA256, &d.PageCount, &d.SourceType, &d.ProcessingStatus, &d.ErrorMessage, &d.CreatedAt, &d.UpdatedAt); err == nil {
			docs = append(docs, d)
		}
	}
	c.JSON(200, docs)
}
func (s *Server) getDocument(c *gin.Context) {
	d, err := s.fetchDocument(c, c.Param("id"))
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	c.JSON(200, d)
}
func (s *Server) fetchDocument(c *gin.Context, id string) (models.Document, error) {
	var d models.Document
	err := s.db.QueryRowContext(c, `SELECT id,original_filename,storage_key,mime_type,file_size,sha256,page_count,source_type,processing_status,error_message,created_at,updated_at FROM documents WHERE id=?`, id).Scan(&d.ID, &d.OriginalFilename, &d.StorageKey, &d.MimeType, &d.FileSize, &d.SHA256, &d.PageCount, &d.SourceType, &d.ProcessingStatus, &d.ErrorMessage, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}
func (s *Server) streamDocument(c *gin.Context) {
	d, err := s.fetchDocument(c, c.Param("id"))
	if err != nil {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	}
	obj, err := s.store.Get(c, d.StorageKey)
	if err != nil {
		c.JSON(500, gin.H{"error": "storage read failed"})
		return
	}
	defer obj.Close()
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("inline; filename=%q", d.OriginalFilename))
	io.Copy(c.Writer, obj)
}
func (s *Server) getDocumentContent(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT p.page_number,p.text,COALESCE(p.width,0),COALESCE(p.height,0),d.extraction_source,d.native_word_count,d.ocr_word_count,d.ocr_confidence,d.image_area_ratio FROM document_pages p LEFT JOIN document_page_diagnostics d ON d.document_id=p.document_id AND d.page_number=p.page_number WHERE p.document_id=? ORDER BY p.page_number`, c.Param("id"))
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	pages := []models.DocumentPage{}
	for rows.Next() {
		var p models.DocumentPage
		if err := rows.Scan(&p.PageNumber, &p.Text, &p.Width, &p.Height, &p.ExtractionSource, &p.NativeWordCount, &p.OCRWordCount, &p.OCRConfidence, &p.ImageAreaRatio); err != nil {
			c.JSON(500, gin.H{"error": "database scan failed"})
			return
		}
		pages = append(pages, p)
	}
	c.JSON(200, gin.H{"pages": pages})
}

func (s *Server) getDocumentLayout(c *gin.Context) {
	page := c.Query("page")
	query := `SELECT id,page_number,element_order,element_type,extraction_source,text,x1,y1,x2,y2,x1_normalized,y1_normalized,x2_normalized,y2_normalized,confidence,block_number,line_number,word_number FROM document_elements WHERE document_id=?`
	args := []any{c.Param("id")}
	if page != "" {
		query += ` AND page_number=?`
		args = append(args, page)
	}
	query += ` ORDER BY page_number, element_order`
	rows, err := s.db.QueryContext(c, query, args...)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	elements := []models.DocumentElement{}
	for rows.Next() {
		var e models.DocumentElement
		if err := rows.Scan(&e.ID, &e.PageNumber, &e.Order, &e.ElementType, &e.ExtractionSource, &e.Text, &e.X1, &e.Y1, &e.X2, &e.Y2, &e.X1Normalized, &e.Y1Normalized, &e.X2Normalized, &e.Y2Normalized, &e.Confidence, &e.BlockNumber, &e.LineNumber, &e.WordNumber); err != nil {
			c.JSON(500, gin.H{"error": "database scan failed"})
			return
		}
		elements = append(elements, e)
	}
	c.JSON(200, gin.H{"elements": elements, "count": len(elements)})
}

func (s *Server) reprocessDocument(c *gin.Context) {
	doc, err := s.fetchDocument(c, c.Param("id"))
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if doc.ProcessingStatus == "PARSING" {
		c.JSON(409, gin.H{"error": "document is already being processed"})
		return
	}
	go s.processDocument(context.Background(), doc)
	c.JSON(202, gin.H{"status": "reprocessing", "document_id": doc.ID})
}

func (s *Server) reprocessDataset(c *gin.Context) {
	datasetID := c.Param("id")
	rows, err := s.db.QueryContext(c, `SELECT d.id,d.original_filename,d.storage_key,d.mime_type,d.file_size,d.sha256,d.page_count,d.source_type,d.processing_status,d.error_message,d.created_at,d.updated_at FROM dataset_documents dd JOIN documents d ON d.id=dd.document_id WHERE dd.dataset_id=? ORDER BY dd.split,d.original_filename`, datasetID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	docs := []models.Document{}
	for rows.Next() {
		var d models.Document
		if err := rows.Scan(&d.ID, &d.OriginalFilename, &d.StorageKey, &d.MimeType, &d.FileSize, &d.SHA256, &d.PageCount, &d.SourceType, &d.ProcessingStatus, &d.ErrorMessage, &d.CreatedAt, &d.UpdatedAt); err != nil {
			rows.Close()
			c.JSON(500, gin.H{"error": "database scan failed"})
			return
		}
		docs = append(docs, d)
	}
	rows.Close()
	if len(docs) == 0 {
		c.JSON(400, gin.H{"error": "dataset has no documents"})
		return
	}
	go func(items []models.Document) {
		for _, doc := range items {
			s.processDocument(context.Background(), doc)
		}
	}(docs)
	c.JSON(202, gin.H{"status": "reprocessing", "dataset_id": datasetID, "document_count": len(docs), "mode": "sequential"})
}

func (s *Server) deleteDocument(c *gin.Context) {
	d, err := s.fetchDocument(c, c.Param("id"))
	if err != nil {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	}
	if err := s.store.Remove(c, d.StorageKey); err != nil {
		c.JSON(500, gin.H{"error": "storage delete failed"})
		return
	}
	if _, err := s.db.ExecContext(c, `DELETE FROM documents WHERE id=?`, d.ID); err != nil {
		c.JSON(500, gin.H{"error": "database delete failed"})
		return
	}
	c.Status(204)
}

func (s *Server) processDocument(ctx context.Context, doc models.Document) {
	runID := uuid.NewString()
	_, _ = s.db.ExecContext(ctx, `UPDATE documents SET processing_status='PARSING', error_message=NULL WHERE id=?`, doc.ID)
	_, _ = s.db.ExecContext(ctx, `INSERT INTO processing_runs (id,document_id,pipeline_name,pipeline_version,status,started_at) VALUES (?,?,?,'v3-hybrid-ocr','RUNNING',NOW(6))`, runID, doc.ID, "layout_pdf_parser")

	obj, err := s.store.Get(ctx, doc.StorageKey)
	if err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	defer obj.Close()

	out, err := s.intel.Process(ctx, doc.OriginalFilename, obj)
	if err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM document_elements WHERE document_id=?`, doc.ID); err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM document_page_diagnostics WHERE document_id=?`, doc.ID); err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM document_pages WHERE document_id=?`, doc.ID); err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	for _, p := range out.Pages {
		if _, err = tx.ExecContext(ctx, `INSERT INTO document_pages (id,document_id,page_number,text,width,height) VALUES (?,?,?,?,?,?)`, uuid.NewString(), doc.ID, p.PageNumber, p.Text, p.Width, p.Height); err != nil {
			s.failProcessing(ctx, doc.ID, runID, err)
			return
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO document_page_diagnostics (document_id,page_number,extraction_source,native_word_count,ocr_word_count,ocr_confidence,image_area_ratio) VALUES (?,?,?,?,?,?,?)`, doc.ID, p.PageNumber, p.ExtractionSource, p.NativeWordCount, p.OCRWordCount, p.OCRConfidence, p.ImageAreaRatio); err != nil {
			s.failProcessing(ctx, doc.ID, runID, err)
			return
		}
		for _, e := range p.Elements {
			if _, err = tx.ExecContext(ctx, `INSERT INTO document_elements (id,document_id,page_number,element_order,element_type,extraction_source,text,x1,y1,x2,y2,x1_normalized,y1_normalized,x2_normalized,y2_normalized,confidence,block_number,line_number,word_number) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), doc.ID, p.PageNumber, e.Order, e.ElementType, e.ExtractionSource, e.Text, e.X1, e.Y1, e.X2, e.Y2, e.X1Normalized, e.Y1Normalized, e.X2Normalized, e.Y2Normalized, e.Confidence, e.BlockNumber, e.LineNumber, e.WordNumber); err != nil {
				s.failProcessing(ctx, doc.ID, runID, err)
				return
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE documents SET page_count=?, source_type=?, processing_status='PARSED', error_message=NULL WHERE id=?`, out.PageCount, out.SourceType, doc.ID); err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE processing_runs SET status='COMPLETED', completed_at=NOW(6) WHERE id=?`, runID); err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
	if err = tx.Commit(); err != nil {
		s.failProcessing(ctx, doc.ID, runID, err)
		return
	}
}

func (s *Server) failProcessing(ctx context.Context, documentID, runID string, err error) {
	msg := err.Error()
	_, _ = s.db.ExecContext(ctx, `UPDATE documents SET processing_status='FAILED', error_message=? WHERE id=?`, msg, documentID)
	_, _ = s.db.ExecContext(ctx, `UPDATE processing_runs SET status='FAILED', error_message=?, completed_at=NOW(6) WHERE id=?`, msg, runID)
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

var _ = time.Now
