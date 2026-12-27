package files

import (
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"morneven.com/backend/internal/auth"
	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/httpapi"
	"morneven.com/backend/internal/security"
	"morneven.com/backend/internal/storage"
)

var (
	regularFolders = map[string]bool{"uploads": true, "chat": true}
	adminFolders   = map[string]bool{"bot-manager": true, "exports": true}
	staffFolders   = map[string]bool{"gallery": true, "lore": true, "projects": true, "news": true, "map": true}
	safeNameRe     = regexp.MustCompile(`[^a-zA-Z0-9._-]`)
	activeCT       = map[string]bool{
		"image/svg+xml": true, "text/html": true, "application/xhtml+xml": true,
		"text/xml": true, "application/xml": true, "text/javascript": true,
		"application/javascript": true, "application/ecmascript": true, "text/css": true, "application/pdf": true,
	}
)

type dailyQuota struct {
	dayKey string
	count  int
	bytes  int64
}

type Service struct {
	Cfg     *config.Config
	Storage *storage.Service
	Auth    *auth.Service
	Auditor *security.Auditor

	mu            sync.Mutex
	quotas        map[string]dailyQuota
	activeUploads chan struct{}
}

func NewService(cfg *config.Config, store *storage.Service, authSvc *auth.Service, auditor *security.Auditor) *Service {
	maxUp := cfg.MaxConcurrentUpload
	if maxUp <= 0 {
		maxUp = 4
	}
	return &Service{
		Cfg:           cfg,
		Storage:       store,
		Auth:          authSvc,
		Auditor:       auditor,
		quotas:        make(map[string]dailyQuota),
		activeUploads: make(chan struct{}, maxUp),
	}
}

func canUploadToFolder(u *auth.AuthUser, folder string) bool {
	if u == nil || u.Role == "guest" {
		return false
	}
	if auth.HasPL7MaintenanceAccess(u) {
		return true
	}
	if adminFolders[folder] {
		return false
	}
	if staffFolders[folder] {
		return u.Level >= 6
	}
	return regularFolders[folder]
}

func (s *Service) checkQuota(userID string, size int64) (bool, string) {
	day := time.Now().UTC().Format("2006-01-02")
	maxBytes := int64(s.Cfg.MaxDailyUploadMB) * 1024 * 1024
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.quotas) > 4000 {
		s.quotas = make(map[string]dailyQuota)
	}
	q := s.quotas[userID]
	if q.dayKey != day {
		q = dailyQuota{dayKey: day}
	}
	if q.count+1 > s.Cfg.MaxDailyUploadCount {
		return false, "Daily upload count limit reached"
	}
	if q.bytes+size > maxBytes {
		return false, "Daily upload volume limit reached"
	}
	q.count++
	q.bytes += size
	s.quotas[userID] = q
	return true, ""
}

func (s *Service) Router() http.Handler {
	r := chi.NewRouter()
	r.With(s.Auth.Middleware).Post("/upload", s.handleUpload)
	r.Get("/object", s.handleReadObject)
	return r
}

func (s *Service) handleUpload(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	sc := security.FromContext(r.Context())
	if u == nil || u.Role == "guest" {
		s.Auditor.Record(sc, security.EventInput{Action: "file.upload.blocked", Severity: "medium", Decision: "deny", Resource: "FileUpload"})
		httpapi.Fail(w, http.StatusForbidden, "Authenticated member account is required to upload files", "FORBIDDEN")
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = "uploads"
	}
	if !regularFolders[folder] && !adminFolders[folder] && !staffFolders[folder] {
		httpapi.Fail(w, http.StatusBadRequest, "Validation failed", "VALIDATION_ERROR")
		return
	}
	if !canUploadToFolder(u, folder) {
		s.Auditor.Record(sc, security.EventInput{Action: "file.upload.blocked", Severity: "high", Decision: "deny", Resource: "FileUpload", Metadata: map[string]any{"folder": folder}})
		httpapi.Fail(w, http.StatusForbidden, "Upload to folder '"+folder+"' requires elevated permissions", "FORBIDDEN")
		return
	}
	select {
	case s.activeUploads <- struct{}{}:
		defer func() { <-s.activeUploads }()
	default:
		httpapi.Fail(w, http.StatusServiceUnavailable, "Upload service busy, please retry shortly", "UPLOAD_BUSY")
		return
	}

	maxMB := s.Cfg.MaxUploadMB
	if !auth.HasPL7MaintenanceAccess(u) && u.Level < 6 && maxMB > 10 {
		maxMB = 10
	}
	maxBytes := int64(maxMB) * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1024*1024)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		httpapi.Fail(w, http.StatusBadRequest, "Upload failed", "UPLOAD_ERROR", err.Error())
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpapi.Fail(w, http.StatusBadRequest, "File is required", "VALIDATION_ERROR")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		httpapi.Fail(w, http.StatusBadRequest, "Failed to read file", "UPLOAD_ERROR")
		return
	}
	if int64(len(data)) > maxBytes {
		httpapi.Fail(w, http.StatusRequestEntityTooLarge, "File exceeds upload limit", "FILE_TOO_LARGE")
		return
	}
	if !auth.HasPL7MaintenanceAccess(u) && u.Level < 6 {
		if ok, reason := s.checkQuota(u.ID, int64(len(data))); !ok {
			httpapi.Fail(w, http.StatusTooManyRequests, reason, "UPLOAD_QUOTA_EXCEEDED")
			return
		}
	}

	safeName := safeNameRe.ReplaceAllString(path.Base(hdr.Filename), "_")
	if safeName == "" || safeName == "." || safeName == ".." {
		httpapi.Fail(w, http.StatusBadRequest, "Invalid file name", "VALIDATION_ERROR")
		return
	}
	objectPath := folder + "/" + time.Now().UTC().Format("20060102150405") + "-" + uuid.NewString() + "-" + safeName
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = mime.TypeByExtension(path.Ext(safeName))
	}
	scan := security.InspectFileBytes(objectPath, ct, data)
	if scan.Verdict == security.VerdictBlocked {
		s.Auditor.Record(sc, security.EventInput{Action: "file.upload.blocked", Severity: "high", Decision: "deny", Resource: "FileUpload", Metadata: map[string]any{"reason": scan.Reason}})
		httpapi.Fail(w, http.StatusBadRequest, "Upload rejected: "+scan.Reason, "FILE_BLOCKED")
		return
	}
	if scan.MIME != "" {
		ct = scan.MIME
	}
	urlRef, err := s.Storage.Save(r.Context(), objectPath, data, ct)
	if err != nil {
		httpapi.Fail(w, http.StatusInternalServerError, "Failed to save file", "STORAGE_ERROR")
		return
	}
	httpapi.OKStatus(w, http.StatusCreated, map[string]any{
		"objectPath": objectPath,
		"url":        urlRef,
		"proxyUrl":   storage.BuildObjectProxyURL(objectPath, "/api/files/object"),
		"size":       len(data),
		"mime":       ct,
		"sha256":     scan.SHA256,
	})
}

func (s *Service) handleReadObject(w http.ResponseWriter, r *http.Request) {
	rawPath := storage.NormalizeObjectPath(r.URL.Query().Get("path"))
	if !storage.IsReadableObjectPath(rawPath) {
		httpapi.Fail(w, http.StatusBadRequest, "Invalid object path", "VALIDATION_ERROR")
		return
	}
	if !storage.IsPublicObjectPath(rawPath) {
		// Require auth for non-public objects
		s.Auth.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.serveObject(w, r, rawPath)
		})).ServeHTTP(w, r)
		return
	}
	s.serveObject(w, r, rawPath)
}

func (s *Service) ServePublicStorage(w http.ResponseWriter, r *http.Request) {
	prefix := strings.TrimRight(s.Cfg.LocalStorageBase, "/") + "/"
	objPath := storage.NormalizeObjectPath(strings.TrimPrefix(r.URL.Path, prefix))
	if !storage.IsPublicObjectPath(objPath) {
		httpapi.Fail(w, http.StatusNotFound, "Not found", "NOT_FOUND")
		return
	}
	s.serveObject(w, r, objPath)
}

func (s *Service) serveObject(w http.ResponseWriter, r *http.Request, objPath string) {
	obj, err := s.Storage.Read(r.Context(), objPath)
	if err != nil {
		httpapi.Fail(w, http.StatusNotFound, "File not found", "NOT_FOUND")
		return
	}
	ct := obj.ContentType
	if ct == "" {
		ct = mime.TypeByExtension(path.Ext(objPath))
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	baseCT := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if r.URL.Query().Get("download") != "" || activeCT[baseCT] {
		w.Header().Set("Content-Disposition", `attachment; filename="`+safeNameRe.ReplaceAllString(path.Base(objPath), "_")+`"`)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if obj.ETag != "" {
		w.Header().Set("ETag", obj.ETag)
	}
	if storage.IsPublicObjectPath(objPath) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(obj.Data)
}
