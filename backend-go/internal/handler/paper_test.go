package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"researchai/internal/config"
	"researchai/internal/model"
	auth "researchai/internal/pkg/jwt"
	"researchai/internal/service"
)

type paperFixture struct {
	api    *API
	router http.Handler
	tokens map[string]string
}

func newPaperFixture(t *testing.T) paperFixture {
	t.Helper()
	root := t.TempDir()
	db, err := model.Open("sqlite", filepath.Join(root, "test.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"INSERT INTO users(id,login_name,name,role) VALUES('student','student','Student','student'),('other','other','Other','student'),('mentor','mentor','Mentor','mentor')",
		"INSERT INTO projects(id,code,student_id,mentor_id,name) VALUES('proj-a','A','student','mentor','A'),('proj-b','B','student','mentor','B'),('proj-other','Other','other','mentor','Other')",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	var cfg config.Config
	cfg.Auth.Secret = strings.Repeat("test-secret-", 4)
	cfg.Server.Upload = filepath.Join(root, "uploads")
	api := New(db, cfg)
	fixture := paperFixture{api: api, router: api.Routes(), tokens: map[string]string{}}
	for _, user := range []string{"student", "other", "mentor"} {
		token, err := auth.Issue(user, cfg.Auth.Secret)
		if err != nil {
			t.Fatal(err)
		}
		fixture.tokens[user] = token
	}
	return fixture
}

func (f paperFixture) call(method, path, user string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, nil)
	return f.serve(req, user)
}

func (f paperFixture) serve(req *http.Request, user string) *httptest.ResponseRecorder {
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+f.tokens[user])
	}
	rr := httptest.NewRecorder()
	f.router.ServeHTTP(rr, req)
	return rr
}

func paperMultipart(t *testing.T, project, filename, contentType string, data []byte, fields map[string]string, copies int) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := 0; i < copies; i++ {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
		if contentType != "" {
			header.Set("Content-Type", contentType)
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	// Browsers may send metadata after the file part.
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/projects/"+project+"/papers", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func samplePDF(text string) []byte {
	var body strings.Builder
	body.WriteString("%PDF-1.4\n")
	stream := "BT /F1 12 Tf 50 700 Td (" + text + ") Tj ET\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	offsets := []int{0}
	for i, object := range objects {
		offsets = append(offsets, body.Len())
		fmt.Fprintf(&body, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := body.Len()
	fmt.Fprintf(&body, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&body, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&body, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return []byte(body.String())
}

func paperEnvelope(t *testing.T, rr *httptest.ResponseRecorder, status, code int, data any) {
	t.Helper()
	var envelope struct {
		Code    int             `json:"code"`
		TraceID string          `json:"trace_id"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v: %s", err, rr.Body)
	}
	if rr.Code != status || envelope.Code != code || envelope.TraceID == "" {
		t.Fatalf("want HTTP %d/code %d, got HTTP %d: %s", status, code, rr.Code, rr.Body)
	}
	if data != nil {
		if err := json.Unmarshal(envelope.Data, data); err != nil {
			t.Fatal(err)
		}
	}
}

func paperFileCount(t *testing.T, root string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(root, func(_ string, item fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !item.IsDir() {
			count++
			if !strings.HasSuffix(item.Name(), ".pdf") {
				t.Errorf("temporary upload left behind: %s", item.Name())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

type acceptedPaper struct {
	PaperID     string            `json:"paper_id"`
	ParseStatus string            `json:"parse_status"`
	Paper       service.PaperItem `json:"paper"`
}

func TestPaperUploadAndReading(t *testing.T) {
	f := newPaperFixture(t)
	pdf := samplePDF("Research evidence")
	req := paperMultipart(t, "proj-a", `..\unsafe\research.PDF`, "application/pdf", pdf,
		map[string]string{"title": " Research paper ", "authors": "Alice", "year": "2026", "venue": "Test venue", "category": "NLP", "project_id": "proj-b"}, 1)
	var accepted acceptedPaper
	paperEnvelope(t, f.serve(req, "student"), 202, 0, &accepted)
	if accepted.PaperID == "" || accepted.Paper.ID != accepted.PaperID || accepted.ParseStatus != "pending" ||
		accepted.Paper.Title != "Research paper" || !accepted.Paper.HasFile || accepted.Paper.PageCount != nil || accepted.Paper.IsSample {
		t.Fatalf("unexpected accepted paper: %+v", accepted)
	}
	var stored model.Paper
	if err := f.api.DB.Where("id=?", accepted.PaperID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pdf)
	if stored.ProjectID != "proj-a" || stored.FileSHA256 == nil || *stored.FileSHA256 != hex.EncodeToString(sum[:]) ||
		stored.FilePath == nil || *stored.FilePath != "proj-a/"+stored.ID+".pdf" || stored.IndexVersion != 0 {
		t.Fatalf("wrong stored record: %+v", stored)
	}
	path := "/projects/proj-a/papers/" + accepted.PaperID
	var detail service.PaperItem
	rr := f.call("GET", path, "student")
	paperEnvelope(t, rr, 200, 0, &detail)
	if detail.Authors != "Alice" || detail.Year != "2026" || detail.Venue != "Test venue" || detail.Category != "NLP" {
		t.Fatalf("metadata lost: %+v", detail)
	}
	if strings.Contains(rr.Body.String(), "file_path") || strings.Contains(rr.Body.String(), "file_sha256") {
		t.Fatal("storage details leaked in public representation")
	}
	var listed []service.PaperItem
	paperEnvelope(t, f.call("GET", "/projects/proj-a/papers", "student"), 200, 0, &listed)
	if len(listed) != 1 || listed[0].ID != accepted.PaperID {
		t.Fatalf("paper missing from list: %+v", listed)
	}
	var otherList []service.PaperItem
	paperEnvelope(t, f.call("GET", "/projects/proj-b/papers", "student"), 200, 0, &otherList)
	if otherList == nil || len(otherList) != 0 {
		t.Fatal("empty project must return [] without papers from another project")
	}
	rr = f.call("GET", path+"/file", "student")
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "application/pdf" || !bytes.Equal(rr.Body.Bytes(), pdf) {
		t.Fatalf("original PDF changed or unreadable: HTTP %d %s", rr.Code, rr.Body)
	}
	rangeRequest := httptest.NewRequest("GET", "/api/v1"+path+"/file", nil)
	rangeRequest.Header.Set("Range", "bytes=0-4")
	rr = f.serve(rangeRequest, "student")
	if rr.Code != 206 || rr.Body.String() != "%PDF-" {
		t.Fatalf("range download failed: HTTP %d %s", rr.Code, rr.Body)
	}
	var pages service.PaperPages
	paperEnvelope(t, f.call("GET", path+"/pages", "student"), 200, 0, &pages)
	if pages.PaperID != stored.ID || pages.Pages == nil || len(pages.Pages) != 0 {
		t.Fatalf("pending paper has incorrect page response: %+v", pages)
	}
	for pageNo := 1; pageNo <= 2; pageNo++ {
		if err := f.api.DB.Create(&model.PaperPage{ID: model.ID(), ProjectID: "proj-a", PaperID: stored.ID,
			PageNo: pageNo, Content: fmt.Sprintf("page %d", pageNo), KeyPointsJSON: "[]"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	paperEnvelope(t, f.call("GET", path+"/pages?from=2&to=2", "student"), 200, 0, &pages)
	if len(pages.Pages) != 1 || pages.Pages[0].PageNo != 2 || pages.Pages[0].Content != "page 2" {
		t.Fatalf("page range ignored: %+v", pages)
	}
	for _, suffix := range []string{"", "/file", "/pages"} {
		paperEnvelope(t, f.call("GET", "/projects/proj-b/papers/"+stored.ID+suffix, "student"), 404, 40401, nil)
		paperEnvelope(t, f.call("GET", path+suffix, "other"), 403, 40301, nil)
		paperEnvelope(t, f.call("GET", path+suffix, "mentor"), 403, 40302, nil)
	}
	paperEnvelope(t, f.call("GET", path+"/pages?from=2&to=1", "student"), 400, 40001, nil)
	if err := f.api.DB.Model(&model.Paper{}).Where("id=?", stored.ID).Update("file_path", "../private.pdf").Error; err != nil {
		t.Fatal(err)
	}
	paperEnvelope(t, f.call("GET", path+"/file", "student"), 404, 40401, nil)
}

func TestPaperUploadDeduplication(t *testing.T) {
	f := newPaperFixture(t)
	pdf := samplePDF("Identical file")
	upload := func(project, name string) *httptest.ResponseRecorder {
		return f.serve(paperMultipart(t, project, name, "application/octet-stream", pdf, nil, 1), "student")
	}
	var original acceptedPaper
	paperEnvelope(t, upload("proj-a", "first.pdf"), 202, 0, &original)
	for _, state := range []string{"pending", "processing", "ready", "failed", "deleting"} {
		if err := f.api.DB.Model(&model.Paper{}).Where("id=?", original.PaperID).Update("parse_status", state).Error; err != nil {
			t.Fatal(err)
		}
		var duplicate service.DuplicatePaperError
		paperEnvelope(t, upload("proj-a", "renamed.pdf"), 409, 40011, &duplicate)
		if duplicate.PaperID != original.PaperID || duplicate.ParseStatus != state {
			t.Fatalf("duplicate response lost existing ID/status: %+v", duplicate)
		}
	}
	if count := paperFileCount(t, f.api.Cfg.Server.Upload); count != 1 {
		t.Fatalf("duplicate uploads left %d files", count)
	}
	var other acceptedPaper
	paperEnvelope(t, upload("proj-b", "first.pdf"), 202, 0, &other)
	if other.PaperID == original.PaperID || other.Paper.Title != "first" {
		t.Fatal("cross-project uploads need independent IDs and a filename-derived title")
	}
	if err := f.api.DB.Model(&model.Paper{}).Where("id=?", original.PaperID).Update("parse_status", "deleted").Error; err != nil {
		t.Fatal(err)
	}
	var replacement acceptedPaper
	paperEnvelope(t, upload("proj-a", "first.pdf"), 202, 0, &replacement)
	if replacement.PaperID == original.PaperID {
		t.Fatal("re-upload after deletion must use a new paper ID")
	}
	for _, suffix := range []string{"", "/file", "/pages"} {
		paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+original.PaperID+suffix, "student"), 404, 40401, nil)
	}
}

func TestPaperConcurrentDuplicateUpload(t *testing.T) {
	f := newPaperFixture(t)
	const total = 8
	requests := make([]*http.Request, total)
	for i := range requests {
		requests[i] = paperMultipart(t, "proj-a", fmt.Sprintf("paper-%d.pdf", i), "application/pdf", samplePDF("same"), nil, 1)
	}
	var group sync.WaitGroup
	responses := make([]*httptest.ResponseRecorder, total)
	for i, req := range requests {
		group.Add(1)
		go func() {
			defer group.Done()
			responses[i] = f.serve(req, "student")
		}()
	}
	group.Wait()
	acceptedCount := 0
	id := ""
	for _, rr := range responses {
		if rr.Code == 202 {
			acceptedCount++
			var accepted acceptedPaper
			paperEnvelope(t, rr, 202, 0, &accepted)
			id = accepted.PaperID
		} else {
			paperEnvelope(t, rr, 409, 40011, nil)
		}
	}
	if acceptedCount != 1 {
		t.Fatalf("want one accepted upload, got %d", acceptedCount)
	}
	for _, rr := range responses {
		if rr.Code == 409 {
			var duplicate service.DuplicatePaperError
			paperEnvelope(t, rr, 409, 40011, &duplicate)
			if duplicate.PaperID != id {
				t.Fatal("concurrent duplicates must reference the winning upload")
			}
		}
	}
	var count int64
	if err := f.api.DB.Table("papers").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("want one paper record, got %d: %v", count, err)
	}
	if count := paperFileCount(t, f.api.Cfg.Server.Upload); count != 1 {
		t.Fatalf("concurrent uploads left %d files", count)
	}
}

func TestPaperUploadValidationAndAuthorization(t *testing.T) {
	for _, test := range []struct {
		name, filename, contentType string
		data                        []byte
		copies                      int
	}{
		{"missing file", "test.pdf", "application/pdf", nil, 0},
		{"empty file", "test.pdf", "application/pdf", nil, 1},
		{"wrong extension", "test.txt", "application/pdf", samplePDF("test"), 1},
		{"wrong MIME", "test.pdf", "text/plain", samplePDF("test"), 1},
		{"fake PDF", "test.pdf", "application/pdf", []byte("this is not a PDF"), 1},
		{"multiple files", "test.pdf", "application/pdf", samplePDF("test"), 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newPaperFixture(t)
			rr := f.serve(paperMultipart(t, "proj-a", test.filename, test.contentType, test.data, nil, test.copies), "student")
			paperEnvelope(t, rr, 400, 40001, nil)
			if count := paperFileCount(t, f.api.Cfg.Server.Upload); count != 0 {
				t.Fatal("invalid upload wrote an original")
			}
		})
	}
	f := newPaperFixture(t)
	for _, test := range []struct {
		name, user, project, header string
		status, code                int
	}{
		{"no token", "", "proj-a", "", 401, 40101},
		{"other student", "other", "proj-a", "", 403, 40301},
		{"mentor", "mentor", "proj-a", "", 403, 40302},
		{"conflicting project header", "student", "proj-a", "proj-b", 403, 40301},
		{"unauthorized project", "student", "proj-other", "", 403, 40301},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := paperMultipart(t, test.project, "paper.pdf", "application/pdf", samplePDF("test"), nil, 1)
			req.Header.Set("X-Project-ID", test.header)
			paperEnvelope(t, f.serve(req, test.user), test.status, test.code, nil)
		})
	}
	jsonReq := httptest.NewRequest("POST", "/api/v1/projects/proj-a/papers", strings.NewReader(`{"file":"fake.pdf"}`))
	jsonReq.Header.Set("Content-Type", "application/json")
	paperEnvelope(t, f.serve(jsonReq, "student"), 400, 40001, nil)
	broken := httptest.NewRequest("POST", "/api/v1/projects/proj-a/papers", strings.NewReader("--broken"))
	broken.Header.Set("Content-Type", "multipart/form-data; boundary=broken")
	paperEnvelope(t, f.serve(broken, "student"), 400, 40001, nil)
	if count := paperFileCount(t, f.api.Cfg.Server.Upload); count != 0 {
		t.Fatal("unauthorized request wrote a file")
	}
}

func TestLargePDFUploadTemporaryStorage(t *testing.T) {
	f := newPaperFixture(t)
	root := t.TempDir()
	missing := filepath.Join(root, "missing-tmp")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, missing)
	}
	pdf := append(samplePDF("large PDF"), bytes.Repeat([]byte(" "), 13*1024*1024+307*1024)...)
	upload := func() *httptest.ResponseRecorder {
		return f.serve(paperMultipart(t, "proj-a", "大文件.pdf", "application/pdf", pdf, nil, 1), "student")
	}
	// Model the scratch image: files above the 1 MiB memory budget need a temp directory.
	paperEnvelope(t, upload(), 500, 50001, nil)
	var count int64
	f.api.DB.Table("papers").Count(&count)
	if count != 0 {
		t.Fatal("failed multipart parse created a paper")
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, root)
	}
	var accepted acceptedPaper
	paperEnvelope(t, upload(), 202, 0, &accepted)
	var stored model.Paper
	if err := f.api.DB.Where("id=?", accepted.PaperID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.api.Cfg.Server.Upload, filepath.FromSlash(*stored.FilePath)))
	if err != nil || !bytes.Equal(data, pdf) {
		t.Fatalf("large PDF bytes changed: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("multipart temporary files leaked: %v %v", entries, err)
	}
}

func TestPaperUploadSizeLimit(t *testing.T) {
	for _, test := range []struct {
		name   string
		size   int64
		status int
	}{
		{"exactly 32 MiB including multipart overhead", service.MaxPaperUploadBytes, 202},
		{"PDF one byte too large", service.MaxPaperUploadBytes + 1, 413},
		{"multipart body over limit", service.MaxPaperUploadBytes + (2 << 20), 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newPaperFixture(t)
			data := bytes.Repeat([]byte(" "), int(test.size))
			copy(data, samplePDF("size limit"))
			req := paperMultipart(t, "proj-a", "large.pdf", "", data, nil, 1)
			req.ContentLength = -1 // Limits must also apply when the client does not declare a length.
			code, count := 40001, 0
			if test.status == 202 {
				code, count = 0, 1
			}
			paperEnvelope(t, f.serve(req, "student"), test.status, code, nil)
			if files := paperFileCount(t, f.api.Cfg.Server.Upload); files != count {
				t.Fatalf("wrong file count after size check: %d", files)
			}
		})
	}
}

func TestPaperUploadCleansFilesOnDatabaseFailure(t *testing.T) {
	f := newPaperFixture(t)
	if err := f.api.DB.Exec("CREATE TRIGGER reject_upload BEFORE INSERT ON papers BEGIN SELECT RAISE(ABORT, 'test persistence failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	request := func() *http.Request {
		return paperMultipart(t, "proj-a", "paper.pdf", "application/pdf", samplePDF("test"), nil, 1)
	}
	paperEnvelope(t, f.serve(request(), "student"), 500, 50001, nil)
	if files := paperFileCount(t, f.api.Cfg.Server.Upload); files != 0 {
		t.Fatalf("database failure left %d files", files)
	}
	if err := f.api.DB.Exec("DROP TRIGGER reject_upload").Error; err != nil {
		t.Fatal(err)
	}
	paperEnvelope(t, f.serve(request(), "student"), 202, 0, nil)
}

func TestPaperPagesInclusiveRange(t *testing.T) {
	f := newPaperFixture(t)
	var accepted acceptedPaper
	paperEnvelope(t, f.serve(paperMultipart(t, "proj-a", "pages.pdf", "application/pdf", samplePDF("pages"), nil, 1), "student"), 202, 0, &accepted)
	for _, pageNo := range []int{1, 300, 301} {
		if err := f.api.DB.Create(&model.PaperPage{
			ID: model.ID(), ProjectID: "proj-a", PaperID: accepted.PaperID,
			PageNo: pageNo, Content: fmt.Sprintf("page %d", pageNo), KeyPointsJSON: "[]",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		query  string
		status int
	}{
		{"?from=1&to=300", 200},
		{"?from=2&to=301", 200},
		{"?from=1&to=301", 400},
		{"?from=300&to=600", 400},
		{"?from=0&to=1", 400},
		{"?from=2&to=1", 400},
		{"?from=bad&to=2", 400},
	} {
		t.Run(test.query, func(t *testing.T) {
			code := 0
			if test.status == 400 {
				code = 40001
			}
			paperEnvelope(t, f.call("GET", "/projects/proj-a/papers/"+accepted.PaperID+"/pages"+test.query, "student"), test.status, code, nil)
		})
	}
	// Callers inside Go must obey the same range limit as HTTP callers.
	if _, err := f.api.Library.Pages(context.Background(), "proj-a", accepted.PaperID, 1, 301); !errors.Is(err, service.ErrPaperPageRange) {
		t.Fatalf("service accepted a range larger than 300 pages: %v", err)
	}
}

type cancelPaperReader struct {
	reader *strings.Reader
	cancel context.CancelFunc
	reads  int
}

func (r *cancelPaperReader) Read(buffer []byte) (int, error) {
	r.reads++
	if len(buffer) > 8 {
		buffer = buffer[:8]
	}
	n, err := r.reader.Read(buffer)
	r.cancel()
	return n, err
}

func TestPaperUploadStopsReadingWhenCancelled(t *testing.T) {
	f := newPaperFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &cancelPaperReader{reader: strings.NewReader("%PDF-1.4\n" + strings.Repeat("body", 4096)), cancel: cancel}
	_, err := f.api.Library.Upload(ctx, "proj-a", service.PaperUpload{
		Filename: "cancelled.pdf", ContentType: "application/pdf", Body: reader,
	})
	if !errors.Is(err, context.Canceled) || reader.reads != 1 {
		t.Fatalf("cancelled upload kept reading: reads=%d, err=%v", reader.reads, err)
	}
	if files := paperFileCount(t, f.api.Cfg.Server.Upload); files != 0 {
		t.Fatal("cancelled upload left a file")
	}
	var count int64
	if err := f.api.DB.Table("papers").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("cancelled upload published a record: count=%d, err=%v", count, err)
	}
}
