package service

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/model"
)

const (
	MaxPaperUploadBytes  int64 = 32 << 20
	MaxPaperRequestBytes       = MaxPaperUploadBytes + (1 << 20)
	MaxPaperPageRange          = 300
)

var (
	ErrInvalidPDF     = errors.New("请选择有效的 PDF 文件")
	ErrPaperTooLarge  = errors.New("PDF 文件不能超过 32 MiB")
	ErrPaperPageRange = errors.New("页码必须为正整数，且每次最多读取 300 页")
	validPaperID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)
)

// PaperItem is the public library representation; storage paths and hashes stay private.
type PaperItem struct {
	ID           string   `json:"id"`
	Code         string   `json:"code"`
	Title        string   `json:"title"`
	Authors      string   `json:"authors"`
	Year         string   `json:"year"`
	Venue        string   `json:"venue"`
	Category     string   `json:"category"`
	Tags         []string `gorm:"column:tags_json;serializer:json" json:"tags"`
	TagsReady    bool     `json:"tags_ready"`
	ParseStatus  string   `json:"parse_status"`
	PageCount    *int     `json:"page_count"`
	DatasetInfo  string   `json:"dataset_info"`
	ComputeInfo  string   `json:"compute_info"`
	Focus        string   `json:"focus"`
	Limitation   string   `json:"limitation"`
	LastError    string   `json:"last_error"`
	IndexVersion int      `json:"index_version"`
	IsSample     bool     `json:"is_sample"`
	HasFile      bool     `json:"has_file"`
	SourceURL    string   `json:"source_url,omitempty"`
}

type PaperPageText struct {
	PageNo  int    `json:"page_no"`
	Content string `json:"content"`
}

type PaperPages struct {
	PaperItem
	PaperID   string          `json:"paper_id"`
	PaperCode string          `json:"paper_code"`
	Pages     []PaperPageText `json:"pages"`
}

type PaperUpload struct {
	Filename, ContentType, Title, Authors, Year, Venue, Category string
	Body                                                         io.Reader
}

type DuplicatePaperError struct {
	PaperID     string `json:"paper_id"`
	ParseStatus string `json:"parse_status"`
}

func (e *DuplicatePaperError) Error() string { return "该文献已在本课题中" }

// PaperLibrary owns the Go-side paper ledger and original files. Parsing is a separate worker.
type PaperLibrary struct {
	DB        *gorm.DB
	UploadDir string
}

const paperFields = "id,code,title,authors,year,venue,category,tags_json,(tags_version>0) AS tags_ready,parse_status,page_count,dataset_info,compute_info,focus,limitation,last_error,(CASE WHEN local_index_version>0 THEN local_index_version ELSE index_version END) AS index_version,is_sample,(file_path IS NOT NULL AND file_path <> '') AS has_file,source_url"

func (s *PaperLibrary) query(ctx context.Context, project string) *gorm.DB {
	return s.DB.WithContext(ctx).Table("papers").Scopes(model.ScopeByProject(project)).
		Where("parse_status NOT IN ('deleted','deleting')").Select(paperFields)
}

func (s *PaperLibrary) List(ctx context.Context, project string) ([]PaperItem, error) {
	items := []PaperItem{}
	err := s.query(ctx, project).Order("code").Find(&items).Error
	return items, err
}

func (s *PaperLibrary) Get(ctx context.Context, project, paper string) (PaperItem, error) {
	var item PaperItem
	err := s.query(ctx, project).Where("id=?", paper).Take(&item).Error
	return item, err
}

func (s *PaperLibrary) Pages(ctx context.Context, project, paper string, from, to int) (PaperPages, error) {
	// Both endpoints are inclusive: 1..300 is 300 pages, while 1..301 is too many.
	if from < 1 || to < from || to-from >= MaxPaperPageRange {
		return PaperPages{}, ErrPaperPageRange
	}
	item, err := s.Get(ctx, project, paper)
	if err != nil {
		return PaperPages{}, err
	}
	out := PaperPages{PaperItem: item, PaperID: paper, PaperCode: item.Code, Pages: []PaperPageText{}}
	err = s.DB.WithContext(ctx).Table("paper_pages").Scopes(model.ScopeByProject(project)).
		Select("page_no,content").Where("paper_id=? AND page_no BETWEEN ? AND ?", paper, from, to).
		Order("page_no").Find(&out.Pages).Error
	return out, err
}

type paperUploadReader struct {
	ctx    context.Context
	source io.Reader
}

func (r paperUploadReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(buffer)
}

func removePaperFile(ctx context.Context, filename string) {
	if err := os.Remove(filename); err != nil && !os.IsNotExist(err) {
		slog.WarnContext(ctx, "unable to clean up paper file", "error", err)
	}
}

func (s *PaperLibrary) storageRoot() (string, error) {
	root, err := filepath.Abs(s.UploadDir)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(root)
}

func (s *PaperLibrary) Upload(ctx context.Context, project string, input PaperUpload) (PaperItem, error) {
	if err := ctx.Err(); err != nil {
		return PaperItem{}, err
	}
	if !validPaperID.MatchString(project) || input.Body == nil {
		return PaperItem{}, ErrInvalidPDF
	}
	// The browser's filename is only a display label, never a storage path.
	filename := path.Base(strings.ReplaceAll(input.Filename, `\`, "/"))
	if !strings.EqualFold(path.Ext(filename), ".pdf") {
		return PaperItem{}, ErrInvalidPDF
	}
	if input.ContentType != "" {
		mediaType, _, err := mime.ParseMediaType(input.ContentType)
		if err != nil || (mediaType != "application/pdf" && mediaType != "application/octet-stream") {
			return PaperItem{}, ErrInvalidPDF
		}
	}
	reader := bufio.NewReader(paperUploadReader{ctx: ctx, source: input.Body})
	header, err := reader.Peek(5)
	if err != nil && ctx.Err() != nil {
		return PaperItem{}, ctx.Err()
	}
	if err != nil || string(header) != "%PDF-" {
		return PaperItem{}, ErrInvalidPDF
	}
	root, err := s.storageRoot()
	if err != nil {
		return PaperItem{}, err
	}
	dir := filepath.Join(root, project)
	if err = os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return PaperItem{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return PaperItem{}, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return PaperItem{}, fmt.Errorf("invalid project upload directory")
	}
	temp, err := os.CreateTemp(dir, ".upload-*.tmp")
	if err != nil {
		return PaperItem{}, err
	}
	tempClosed := false
	defer func() {
		if !tempClosed {
			if err := temp.Close(); err != nil {
				slog.WarnContext(ctx, "unable to close temporary paper file", "error", err)
			}
		}
		removePaperFile(ctx, temp.Name())
	}()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(reader, MaxPaperUploadBytes+1))
	if err != nil {
		return PaperItem{}, err
	}
	if size > MaxPaperUploadBytes {
		return PaperItem{}, ErrPaperTooLarge
	}
	if err = ctx.Err(); err != nil {
		return PaperItem{}, err
	}
	if err = temp.Sync(); err != nil {
		return PaperItem{}, err
	}
	err = temp.Close()
	tempClosed = true
	if err != nil {
		return PaperItem{}, err
	}
	id := model.ID()
	relative := path.Join(project, id+".pdf")
	original := filepath.Join(dir, id+".pdf")
	if err = os.Rename(temp.Name(), original); err != nil {
		return PaperItem{}, err
	}
	stored := false
	defer func() {
		if !stored {
			removePaperFile(ctx, original)
		}
	}()
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = strings.TrimSpace(filename[:len(filename)-len(path.Ext(filename))])
		if title == "" {
			title = "未命名论文"
		}
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	paper := model.Paper{
		ID: id, ProjectID: project, Code: "论文-" + id[:8], Title: title,
		Authors: strings.TrimSpace(input.Authors), Year: strings.TrimSpace(input.Year),
		Venue: strings.TrimSpace(input.Venue), Category: strings.TrimSpace(input.Category),
		FileSHA256: &digest, FilePath: &relative, ParseStatus: "pending",
	}
	// No conflict target is intentional: it supports the active-hash partial index in both databases.
	result := s.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&paper)
	if result.Error != nil {
		return PaperItem{}, result.Error
	}
	if result.RowsAffected == 0 {
		var duplicate DuplicatePaperError
		err = s.DB.WithContext(ctx).Table("papers").Scopes(model.ScopeByProject(project)).
			Select("id AS paper_id,parse_status").Where("file_sha256=? AND parse_status <> 'deleted'", digest).Take(&duplicate).Error
		if err != nil {
			return PaperItem{}, err
		}
		return PaperItem{}, &duplicate
	}
	stored = true
	return PaperItem{
		ID: id, Code: paper.Code, Title: title, Authors: paper.Authors, Year: paper.Year,
		Venue: paper.Venue, Category: paper.Category, Tags: []string{}, ParseStatus: "pending", HasFile: true,
	}, nil
}

// AttachPDF attaches an uploaded or downloaded PDF binary onto an existing metadata-only paper record and enqueues parsing.
func (s *PaperLibrary) AttachPDF(ctx context.Context, project, paperID string, input PaperUpload) (PaperItem, error) {
	if err := ctx.Err(); err != nil {
		return PaperItem{}, err
	}
	if !validPaperID.MatchString(project) || !validPaperID.MatchString(paperID) || input.Body == nil {
		return PaperItem{}, ErrInvalidPDF
	}
	var record model.Paper
	if err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(project)).
		Where("id = ? AND parse_status NOT IN ('deleted','deleting')", paperID).
		Take(&record).Error; err != nil {
		return PaperItem{}, err
	}
	if record.ParseStatus == "processing" {
		return PaperItem{}, ErrPaperBusy
	}
	filename := path.Base(strings.ReplaceAll(input.Filename, `\`, "/"))
	if filename != "" && !strings.EqualFold(path.Ext(filename), ".pdf") {
		return PaperItem{}, ErrInvalidPDF
	}
	if input.ContentType != "" {
		mediaType, _, err := mime.ParseMediaType(input.ContentType)
		if err != nil || (mediaType != "application/pdf" && mediaType != "application/octet-stream") {
			return PaperItem{}, ErrInvalidPDF
		}
	}
	reader := bufio.NewReader(paperUploadReader{ctx: ctx, source: input.Body})
	header, err := reader.Peek(5)
	if err != nil && ctx.Err() != nil {
		return PaperItem{}, ctx.Err()
	}
	if err != nil || string(header) != "%PDF-" {
		return PaperItem{}, ErrInvalidPDF
	}
	root, err := s.storageRoot()
	if err != nil {
		return PaperItem{}, err
	}
	dir := filepath.Join(root, project)
	if err = os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return PaperItem{}, err
	}
	temp, err := os.CreateTemp(dir, ".attach-*.tmp")
	if err != nil {
		return PaperItem{}, err
	}
	tempClosed := false
	defer func() {
		if !tempClosed {
			_ = temp.Close()
		}
		removePaperFile(ctx, temp.Name())
	}()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(reader, MaxPaperUploadBytes+1))
	if err != nil {
		return PaperItem{}, err
	}
	if size > MaxPaperUploadBytes {
		return PaperItem{}, ErrPaperTooLarge
	}
	if err = temp.Sync(); err != nil {
		return PaperItem{}, err
	}
	if err = temp.Close(); err != nil {
		return PaperItem{}, err
	}
	tempClosed = true

	digest := hex.EncodeToString(hash.Sum(nil))
	var other model.Paper
	if err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(project)).
		Where("file_sha256 = ? AND id <> ? AND parse_status <> 'deleted'", digest, paperID).
		Take(&other).Error; err == nil {
		return PaperItem{}, &DuplicatePaperError{PaperID: other.ID, ParseStatus: other.ParseStatus}
	}

	relative := path.Join(project, paperID+".pdf")
	original := filepath.Join(dir, paperID+".pdf")
	if err = os.Rename(temp.Name(), original); err != nil {
		return PaperItem{}, err
	}
	if err = s.DB.WithContext(ctx).Model(&model.Paper{}).
		Scopes(model.ScopeByProject(project)).
		Where("id = ?", paperID).
		Updates(map[string]any{
			"file_sha256":  digest,
			"file_path":    relative,
			"parse_status": "pending",
			"lease_until":  nil,
			"last_error":   "",
		}).Error; err != nil {
		return PaperItem{}, err
	}
	return s.Get(ctx, project, paperID)
}

func (s *PaperLibrary) OpenOriginal(ctx context.Context, project, paper string) (*os.File, error) {
	if !validPaperID.MatchString(project) || !validPaperID.MatchString(paper) {
		return nil, gorm.ErrRecordNotFound
	}
	var record model.Paper
	err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(project)).
		Where("id=? AND parse_status NOT IN ('deleted','deleting')", paper).Take(&record).Error
	if err != nil {
		return nil, err
	}
	if record.FilePath == nil {
		return nil, gorm.ErrRecordNotFound
	}
	stored := strings.ReplaceAll(*record.FilePath, `\`, "/")
	if strings.Contains(stored, ":") || strings.HasPrefix(stored, "/") {
		return nil, gorm.ErrRecordNotFound
	}
	for _, segment := range strings.Split(stored, "/") {
		if segment == ".." {
			return nil, gorm.ErrRecordNotFound
		}
	}
	if path.Clean(stored) != path.Join(project, paper+".pdf") {
		return nil, gorm.ErrRecordNotFound
	}
	root, err := s.storageRoot()
	if err != nil {
		return nil, err
	}
	fullPath := filepath.Join(root, project, paper+".pdf")
	resolved, err := filepath.EvalSymlinks(fullPath)
	if os.IsNotExist(err) || (err == nil && resolved != fullPath) {
		return nil, gorm.ErrRecordNotFound
	}
	if err != nil {
		return nil, err
	}
	file, err := os.Open(fullPath)
	if os.IsNotExist(err) {
		return nil, gorm.ErrRecordNotFound
	}
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		if closeErr := file.Close(); closeErr != nil {
			slog.WarnContext(ctx, "unable to close invalid paper original", "error", closeErr)
		}
		if err != nil {
			return nil, err
		}
		return nil, gorm.ErrRecordNotFound
	}
	return file, nil
}
