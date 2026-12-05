package handler

import (
	"encoding/json"
	"researchai/internal/router"
	"testing"
)

func TestRouterPlanningDoesNotCallModelOrWriteBilling(t *testing.T) {
	api, call, token := setupMember5API(t, "live")
	fake := router.NewFakeRouter(router.FakeBehavior{FailPrimaryBeforeBody: true})
	api.Model = fake
	user := token("student_lin")
	r := call("POST", "/router/simulate", `{"scenario":"case-long","prompt":"编写 Python 绘图代码","dry_run":true,"planning":{"context_tokens":20000,"output_tokens":512,"context_window":8192}}`, user, "")
	var env struct{ Data router.SimulateResponse }
	if err := json.Unmarshal(r.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if r.Code != 200 || env.Data.Analysis == nil || !env.Data.Analysis.OverBudget || env.Data.ActiveTier != router.TierCode || !env.Data.DryRun {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	for _, body := range []string{
		`{"dry_run":false,"planning":{}}`,
		`{"planning":{"context_tokens":-1}}`,
		`{"planning":{"context_tokens":1.5}}`,
		`{"planning":{"output_tokens":8192,"context_window":8192}}`,
	} {
		if r := call("POST", "/router/simulate", body, user, ""); r.Code != 400 {
			t.Fatalf("accepted %s: %s", body, r.Body)
		}
	}
	if r := call("POST", "/router/simulate", `{"planning":{}}`, "", ""); r.Code != 401 {
		t.Fatal("unauthorized planning allowed")
	}
	var n int64
	api.DB.Table("model_call_logs").Count(&n)
	if n != 0 || fake.CallCount() != 0 {
		t.Fatalf("model calls=%d billing rows=%d", fake.CallCount(), n)
	}
}
