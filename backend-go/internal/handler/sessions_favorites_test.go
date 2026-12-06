package handler

import (
	"encoding/json"
	"researchai/internal/model"
	"researchai/internal/service"
	"strings"
	"testing"
)

func TestSessions_ArchiveRestoreSoftDeleteAndIsolation(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	stu, mentor := token("student_lin"), token("mentor_zhu")
	ask := `{"query":"session lifecycle","client_request_id":"session-lifecycle","scope":{}}`
	rr := call("POST", "/projects/proj-a/qa/stream", ask, stu, "proj-a")
	if !strings.Contains(rr.Body.String(), `"status":"completed"`) {
		t.Fatal(rr.Body)
	}
	// The very first frame must identify the reserved session before any body delta.
	firstFrame := strings.SplitN(rr.Body.String(), "\n\n", 2)[0]
	if !strings.HasPrefix(firstFrame, "event: trace") || !strings.Contains(firstFrame, `"session_id":`) || !strings.Contains(firstFrame, `"message_id":`) {
		t.Fatalf("missing early session identity: %s", firstFrame)
	}
	var sessions struct{ Data []model.QASession }
	json.Unmarshal(call("GET", "/projects/proj-a/qa/sessions", "", stu, "proj-a").Body.Bytes(), &sessions)
	sid := sessions.Data[0].ID
	path := "/projects/proj-a/qa/sessions/" + sid
	for _, tc := range []struct {
		method, path, body, tok, scope string
		status                         int
	}{
		{"PATCH", path, `{"archived":true}`, stu, "proj-b", 403},
		{"PATCH", path, `{"archived":true}`, mentor, "proj-a", 403},
		{"PATCH", "/projects/proj-b/qa/sessions/" + sid, `{"archived":true}`, stu, "proj-b", 404},
		{"PATCH", path, `{}`, stu, "proj-a", 400},
		{"PATCH", path, `{"archived":true}`, stu, "proj-a", 200},
	} {
		r := call(tc.method, tc.path, tc.body, tc.tok, tc.scope)
		if r.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, r.Code, r.Body)
		}
	}
	if strings.Contains(call("GET", "/projects/proj-a/qa/sessions", "", stu, "proj-a").Body.String(), sid) {
		t.Fatal("archived session in active list")
	}
	if !strings.Contains(call("GET", "/projects/proj-a/qa/sessions?archived=true", "", stu, "proj-a").Body.String(), sid) {
		t.Fatal("archived session missing")
	}
	if call("GET", path+"/messages", "", stu, "proj-a").Code != 200 {
		t.Fatal("archive lost messages")
	}
	follow := `{"query":"followup","client_request_id":"archived-followup","session_id":"` + sid + `","scope":{}}`
	if call("POST", "/projects/proj-a/qa/stream", follow, stu, "proj-a").Code != 404 {
		t.Fatal("archived session writable")
	}
	if call("PATCH", path, `{"archived":false}`, stu, "proj-a").Code != 200 {
		t.Fatal("restore failed")
	}
	if call("POST", "/projects/proj-a/qa/stream", follow, stu, "proj-a").Code != 200 {
		t.Fatal("restored session not writable")
	}
	if call("DELETE", path, "", stu, "proj-a").Code != 200 {
		t.Fatal("delete failed")
	}
	var n int64
	api.DB.Table("qa_sessions").Where("id=? AND deleted_at IS NOT NULL", sid).Count(&n)
	if n != 1 {
		t.Fatal("session not soft deleted")
	}
	api.DB.Table("qa_messages").Where("session_id=?", sid).Count(&n)
	if n != 4 {
		t.Fatalf("messages not retained: %d", n)
	}
	if call("GET", path+"/messages", "", stu, "proj-a").Code != 404 {
		t.Fatal("deleted session still accessible")
	}
	if call("POST", "/projects/proj-a/qa/stream", ask, stu, "proj-a").Code != 404 {
		t.Fatal("deleted session replayed")
	}
	var mid string
	api.DB.Table("qa_messages").Where("session_id=? AND role='assistant'", sid).Select("id").Limit(1).Scan(&mid)
	for _, target := range []string{"note", "task", "planning"} {
		if r := call("POST", "/projects/proj-a/qa/messages/"+mid+"/convert", `{"target":"`+target+`"}`, stu, "proj-a"); r.Code != 404 {
			t.Fatalf("deleted answer converted to %s: %d %s", target, r.Code, r.Body)
		}
	}
	if r := call("POST", "/projects/proj-a/planning/qa-ideas", `{"message_id":"`+mid+`"}`, stu, "proj-a"); r.Code != 404 {
		t.Fatalf("deleted answer imported to planning: %d %s", r.Code, r.Body)
	}
	if call("PATCH", path, `{"archived":false}`, stu, "proj-a").Code != 404 {
		t.Fatal("deleted session restored")
	}
}

func TestFavorites_SaveOnlyPersistThroughRefreshAndRemoval(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	stu, mentor := token("student_lin"), token("mentor_zhu")
	counts := func() [2]int64 {
		var n [2]int64
		api.DB.Table("papers").Count(&n[0])
		api.DB.Table("plan_stages").Count(&n[1])
		return n
	}
	before := counts()
	for _, rid := range []string{"r1", "r2", "r3", "r1"} {
		r := call("POST", "/projects/proj-a/recommendations/"+rid+"/favorite", "", stu, "proj-a")
		if r.Code != 200 || !strings.Contains(r.Body.String(), `"favorited":true`) {
			t.Fatal(r.Body)
		}
	}
	if counts() != before {
		t.Fatal("saving favorite created papers/tasks")
	}
	for _, tc := range []struct {
		path, tok, scope string
		code             int
	}{
		{"/projects/proj-a/recommendations/rm1/favorite", stu, "proj-a", 404},
		{"/projects/proj-a/recommendations/r1/favorite", stu, "proj-b", 403},
		{"/projects/proj-a/recommendations/r1/favorite", mentor, "proj-a", 403},
	} {
		if r := call("POST", tc.path, "", tc.tok, tc.scope); r.Code != tc.code {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
	}
	r := call("GET", "/projects/proj-a/recommendations?discover=1", "", stu, "proj-a")
	var feed struct{ Data []service.RecommendationView }
	json.Unmarshal(r.Body.Bytes(), &feed)
	if len(feed.Data) != 6 {
		t.Fatalf("refresh should replace all cards: %d %s", r.Code, r.Body)
	}
	for _, item := range feed.Data {
		if item.ID == "r1" || item.ID == "r2" || item.ID == "r3" {
			t.Fatal("old cards still visible")
		}
	}
	if call("DELETE", "/projects/proj-a/recommendations/r1", "", stu, "proj-a").Code != 200 {
		t.Fatal("dismiss failed")
	}
	var favorites struct{ Data []service.RecommendationView }
	json.Unmarshal(call("GET", "/projects/proj-a/favorites", "", stu, "proj-a").Body.Bytes(), &favorites)
	if len(favorites.Data) != 3 {
		t.Fatal("refresh/dismiss lost favorites")
	}
	// A fresh service instance reads snapshots from SQL, independent of the metadata cache.
	saved, err := (service.RecommendationService{DB: api.DB}).Favorites(t.Context(), "proj-a")
	if err != nil || len(saved) != 3 || !saved[0].Favorited {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
	if call("DELETE", "/projects/proj-b/favorites/r1", "", stu, "proj-b").Code != 200 {
		t.Fatal("scoped no-op removal failed")
	}
	if call("DELETE", "/projects/proj-a/favorites/r1", "", stu, "proj-a").Code != 200 {
		t.Fatal("unfavorite failed")
	}
	saved, _ = (service.RecommendationService{DB: api.DB}).Favorites(t.Context(), "proj-a")
	if len(saved) != 2 || counts() != before {
		t.Fatal("unfavorite changed unrelated data")
	}
}
