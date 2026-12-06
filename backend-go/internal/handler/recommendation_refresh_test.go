package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"researchai/internal/model"
	"researchai/internal/service"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProductionRecommendationFeedProvenanceAndRefreshStatus(t *testing.T) {
	api, call, token := setupMember5API(t, "mock")
	stu := token("student_lin")
	const projectID = "proj-a"
	const feed = "/projects/proj-a/recommendations"
	const refresh = feed + "?discover=1&refresh_status=1"
	const favorites = "/projects/proj-a/favorites"

	// Older installations may have both demo seeds and generated fixture rows.
	api.RecOnline = nil
	if r := call("POST", feed+"/r1/favorite", "", stu, projectID); r.Code != http.StatusOK {
		t.Fatal(r.Body)
	}
	var demo struct{ Data []service.RecommendationView }
	if r := call("GET", feed+"?discover=1", "", stu, projectID); r.Code != http.StatusOK ||
		json.Unmarshal(r.Body.Bytes(), &demo) != nil || len(demo.Data) == 0 {
		t.Fatalf("failed to generate legacy fixture cards: %d %s", r.Code, r.Body)
	}
	fixture := demo.Data[0]
	if r := call("POST", feed+"/"+fixture.ID+"/favorite", "", stu, projectID); r.Code != http.StatusOK {
		t.Fatal(r.Body)
	}

	// A separately sourced copy of the same title is real and must not be filtered.
	// Unknown historical records are also preserved rather than guessed to be demos.
	for _, row := range []model.Recommendation{
		{ID: "rec-ax-proj-2601.00001", ProjectID: projectID, RecType: "frontier", Title: fixture.Title},
		{ID: "historical-unclassified", ProjectID: projectID, RecType: "similar", Title: "Other Recommendation"},
	} {
		if err := api.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	api.Cfg.Profile = "production"
	var calls, scenario atomic.Int32
	const empty = `<feed xmlns="http://www.w3.org/2005/Atom"></feed>`
	const result = `<feed xmlns="http://www.w3.org/2005/Atom">
	  <entry>
	    <id>https://arxiv.org/abs/2611.99999v1</id>
	    <published>2026-11-10T00:00:00Z</published>
	    <title>Retrieval Augmented Generation with Knowledge Graphs</title>
	    <summary>RAG with retrieval and reranking for large language model question answering.</summary>
	  </entry>
	</feed>`
	search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		switch scenario.Load() {
		case 0:
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		case 1:
			_, _ = w.Write([]byte(empty))
		default:
			_, _ = w.Write([]byte(result))
		}
	}))
	defer search.Close()
	api.RecOnline = service.NewOnlineAcademicFetcher(service.OnlineAcademicConfig{
		EnableArXiv: true, ArXivBaseURL: search.URL, HTTPClient: search.Client(),
		Now: func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) },
	})

	read := func(url string) []service.RecommendationView {
		t.Helper()
		var env struct{ Data []service.RecommendationView }
		r := call("GET", url, "", stu, projectID)
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &env) != nil {
			t.Fatalf("expected legacy array, got %d %s", r.Code, r.Body)
		}
		return env.Data
	}
	initial := read(feed)
	if len(initial) != 2 || initial[0].ID != "historical-unclassified" || initial[1].ID != "rec-ax-proj-2601.00001" {
		t.Fatalf("legacy demo/fixture should be hidden without removing real rows: %+v", initial)
	}
	if calls.Load() != 0 {
		t.Fatal("loading feed triggered online search")
	}

	for i, stage := range []struct {
		status     string
		items, new int
	}{
		{"search_failed", 2, 0},
		{"no_results", 2, 0},
		{"updated", 1, 1},
		{"no_results", 1, 0}, // A fresh search still found only the already visible card.
	} {
		scenario.Store(int32(i))
		before := calls.Load()
		var env struct{ Data service.RecommendationRefresh }
		r := call("GET", refresh, "", stu, projectID)
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &env) != nil ||
			env.Data.Status != stage.status || env.Data.Count != stage.new || len(env.Data.Items) != stage.items {
			t.Fatalf("expected %+v, got %d %s", stage, r.Code, r.Body)
		}
		if calls.Load() == before {
			t.Fatal("explicit refresh reused stale provider cache")
		}
	}
	if items := read(feed); len(items) != 1 || !strings.HasPrefix(items[0].ID, "rec-ax-") ||
		items[0].Title != "Retrieval Augmented Generation with Knowledge Graphs" {
		t.Fatalf("new online item not stored in feed: %+v", items)
	}

	saved := read(favorites)
	if len(saved) != 2 {
		t.Fatalf("favorite snapshots changed: %+v", saved)
	}
	var rows int64
	if err := api.DB.Model(&model.Recommendation{}).
		Where("id IN ?", []string{"r1", fixture.ID, "historical-unclassified"}).Count(&rows).Error; err != nil || rows != 3 {
		t.Fatalf("old rows were deleted: %d, %v", rows, err)
	}
}
