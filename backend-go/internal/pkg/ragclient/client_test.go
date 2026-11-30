package ragclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"researchai/contracts"
)

func TestSharedExamples(t *testing.T) {
	raw, e := contracts.Files.ReadFile("rag.json")
	if e != nil {
		t.Fatal(e)
	}
	examples := map[string]json.RawMessage{}
	if e = json.Unmarshal(raw, &examples); e != nil {
		t.Fatal(e)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("X-Trace-ID") != "sample" {
			t.Error("internal headers missing")
		}
		method := "search"
		if r.URL.Path == "/internal/parse_pdf" {
			method = "parse"
		} else if r.URL.Path != "/internal/search" {
			t.Error("unexpected path")
		}
		var actual, want map[string]any
		if err := json.NewDecoder(r.Body).Decode(&actual); err != nil {
			t.Error(err)
		}
		if err := json.Unmarshal(examples[method+"_request"], &want); err != nil {
			t.Error(err)
		}
		if !reflect.DeepEqual(actual, want) {
			t.Errorf("%s request mismatch: %v", method, actual)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(examples[method+"_response"])
	}))
	defer s.Close()
	client := New(s.URL, "test", 5)
	p, e := client.Parse(context.Background(), "sample", "proj-a", "paper1", "论文A", 1)
	if e != nil || len(p.Pages) != 1 || p.Pages[0].No != 1 {
		t.Fatalf("parse: %v %v", p, e)
	}
	hits, e := client.Search(context.Background(), "sample", "proj-a", "retrieval", map[string]int{"paper1": 1})
	if e != nil || len(hits) != 1 || hits[0].Version != 1 || hits[0].Excerpt == "" {
		t.Fatalf("search: %v %v", hits, e)
	}
}
