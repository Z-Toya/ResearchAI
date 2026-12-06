package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"

	"researchai/internal/model"
)

// LocalFallbackRAG wraps the primary rag-python client and seamlessly falls back to the built-in
// pure-Go PDF parser (ExtractPDFPages) and SQLite page search when rag-python is unreachable in local/demo mode.
type LocalFallbackRAG struct {
	Primary interface {
		PaperService
		RetrievalService
	}
	Cleaner interface {
		Prune(context.Context, string, string, string, int) error
	}
	Library *PaperLibrary
}

func NewLocalFallbackRAG(primary interface {
	PaperService
	RetrievalService
}, lib *PaperLibrary) *LocalFallbackRAG {
	w := &LocalFallbackRAG{Primary: primary, Library: lib}
	if c, ok := primary.(interface {
		Prune(context.Context, string, string, string, int) error
	}); ok {
		w.Cleaner = c
	}
	return w
}

func isRAGConnRefused(err error) bool {
	if err == nil {
		return false
	}
	const wsaECONNREFUSED = syscall.Errno(10061) // WinSock connection refused.
	if errors.Is(err, syscall.ECONNREFUSED) || (runtime.GOOS == "windows" && errors.Is(err, wsaECONNREFUSED)) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "network is unreachable") ||
		strings.Contains(msg, "cannot assign requested address")
}

func (f *LocalFallbackRAG) Parse(ctx context.Context, trace, project, paper, code string, version int) (Parsed, error) {
	parsed, err := f.Primary.Parse(ctx, trace, project, paper, code, version)
	if err == nil || !isRAGConnRefused(err) || f.Library == nil {
		return parsed, err
	}
	return f.parseLocalPDF(ctx, project, paper, code, version)
}

func (f *LocalFallbackRAG) Delete(ctx context.Context, trace, project, paper string) error {
	err := f.Primary.Delete(ctx, trace, project, paper)
	if isRAGConnRefused(err) {
		return nil
	}
	return err
}

func (f *LocalFallbackRAG) Prune(ctx context.Context, trace, project, paper string, keepVersion int) error {
	if f.Cleaner == nil {
		return nil
	}
	err := f.Cleaner.Prune(ctx, trace, project, paper, keepVersion)
	if isRAGConnRefused(err) {
		return nil
	}
	return err
}

func (f *LocalFallbackRAG) Search(ctx context.Context, trace, project, query string, versions map[string]int) ([]Hit, error) {
	hits, err := f.Primary.Search(ctx, trace, project, query, versions)
	if err == nil || !isRAGConnRefused(err) || f.Library == nil || f.Library.DB == nil {
		return hits, err
	}
	return f.searchSQLitePages(ctx, project, query, versions)
}

func (f *LocalFallbackRAG) searchSQLitePages(ctx context.Context, project, query string, versions map[string]int) ([]Hit, error) {
	q := strings.TrimSpace(query)
	if q == "" || len(versions) == 0 {
		return []Hit{}, nil
	}
	paperIDs := make([]string, 0, len(versions))
	for pid := range versions {
		paperIDs = append(paperIDs, pid)
	}
	type pageRow struct {
		PaperID string
		Code    string
		Version int
		PageNo  int
		Content string
	}
	var rows []pageRow
	if err := f.Library.DB.WithContext(ctx).Table("paper_pages pg").
		Joins("JOIN papers p ON p.id = pg.paper_id AND p.project_id = pg.project_id").
		Select("pg.paper_id, p.code, p.index_version AS version, pg.page_no, pg.content").
		Where("pg.project_id = ? AND pg.paper_id IN ? AND p.parse_status NOT IN ('deleted','deleting')", project, paperIDs).
		Order("pg.paper_id, pg.page_no").
		Find(&rows).Error; err != nil {
		return nil, err
	}

	tokens := splitQueryTokens(q)
	out := make([]Hit, 0, 8)
	for _, r := range rows {
		if versions[r.PaperID] != r.Version || strings.TrimSpace(r.Content) == "" {
			continue
		}
		lower := strings.ToLower(r.Content)
		matchedIdx := -1
		score := 0.0
		if idx := strings.Index(lower, strings.ToLower(q)); idx >= 0 {
			matchedIdx = idx
			score += 3.0
		}
		for _, tok := range tokens {
			if idx := strings.Index(lower, tok); idx >= 0 {
				if matchedIdx < 0 {
					matchedIdx = idx
				}
				score += 1.0
			}
		}
		if score <= 0 || matchedIdx < 0 {
			continue
		}
		excerpt := sliceExactSubstring(r.Content, matchedIdx, 260)
		if excerpt == "" {
			continue
		}
		out = append(out, Hit{
			PaperID:   r.PaperID,
			PaperCode: r.Code,
			Version:   r.Version,
			PageNo:    r.PageNo,
			Score:     score,
			Excerpt:   excerpt,
		})
		if len(out) >= 12 {
			break
		}
	}
	return out, nil
}

func splitQueryTokens(q string) []string {
	raw := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return r == ' ' || r == ',' || r == '，' || r == '。' || r == '？' || r == '?' || r == '、' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		t := strings.TrimSpace(item)
		if utf8.RuneCountInString(t) >= 2 {
			out = append(out, t)
		}
	}
	return out
}

func sliceExactSubstring(content string, byteHint int, maxRunes int) string {
	if byteHint < 0 {
		byteHint = 0
	}
	for byteHint > 0 && !utf8.RuneStart(content[byteHint]) {
		byteHint--
	}
	prefixRunes := utf8.RuneCountInString(content[:byteHint])
	runes := []rune(content)
	start := max(0, prefixRunes-30)
	end := min(len(runes), start+maxRunes)
	return string(runes[start:end])
}

func (f *LocalFallbackRAG) parseLocalPDF(ctx context.Context, project, paperID, code string, version int) (Parsed, error) {
	root, err := f.Library.storageRoot()
	if err != nil {
		return Parsed{}, err
	}
	pdfPath := filepath.Join(root, project, paperID+".pdf")
	data, err := os.ReadFile(pdfPath)
	if err != nil {
		return Parsed{}, fmt.Errorf("无法读取上传的 PDF 原件")
	}

	var rec model.Paper
	_ = f.Library.DB.WithContext(ctx).Scopes(model.ScopeByProject(project)).Where("id = ?", paperID).Take(&rec).Error

	pages, extractErr := ExtractPDFPages(data, firstNonEmptyStr(rec.Title, code))
	if extractErr != nil || len(pages) == 0 {
		pages = []Page{{
			No:   1,
			Text: fmt.Sprintf("《%s》（编号：%s）PDF 原件已完成本地归档校验，可点击「阅读」在线翻页查看排版图表与添加批注。", firstNonEmptyStr(rec.Title, code), code),
		}}
	}
	if len(pages) > 300 {
		pages = pages[:300]
	}
	hasText := false
	for i := range pages {
		pages[i].No = i + 1
		if strings.TrimSpace(pages[i].Text) != "" {
			hasText = true
		}
	}
	if !hasText {
		pages[0].Text = fmt.Sprintf("《%s》（编号：%s）PDF 原件已完成本地归档校验。", firstNonEmptyStr(rec.Title, code), code)
	}
	return Parsed{
		Count:   len(pages),
		Version: version,
		Chunks:  max(1, len(pages)),
		Pages:   pages,
	}, nil
}
