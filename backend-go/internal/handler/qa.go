package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
	"researchai/internal/service"
	"sort"
	"strings"
	"time"
)

func jsonText(v any) string { raw, _ := json.Marshal(v); return string(raw) }

type message struct {
	ID, ProjectID, SessionID, ClientRequestID, InputHash, StartedAt, Role, Status, Content, CitationsJSON, TraceJSON, ModelTier string
	LatencyMs                                                                                                                   int64
	TokensIn, TokensOut                                                                                                         *int
	CostCny                                                                                                                     *float64
	CostComplete, IsMock                                                                                                        bool
}

func (m message) done() gin.H {
	return gin.H{"status": m.Status, "session_id": m.SessionID, "message_id": m.ID, "model_tier": m.ModelTier, "latency_ms": m.LatencyMs, "tokens_in": m.TokensIn, "tokens_out": m.TokensOut, "cost_cny": m.CostCny, "cost_complete": m.CostComplete, "is_mock": m.IsMock}
}
func (m message) view() gin.H {
	v := m.done()
	v["id"] = m.ID
	v["role"] = m.Role
	v["client_request_id"] = m.ClientRequestID
	v["content"] = m.Content
	v["citations"] = json.RawMessage(m.CitationsJSON)
	v["trace"] = json.RawMessage(m.TraceJSON)
	v["created_at"] = m.StartedAt
	return v
}
func (a *API) sessions(c *gin.Context) {
	v, e := rows(a.DB.Table("qa_sessions").Where("project_id=?", c.Param("id")).Order("updated_at DESC"))
	if e != nil {
		dbError(c)
		return
	}
	response.OK(c, v)
}
func (a *API) messages(c *gin.Context) {
	pid, sid := c.Param("id"), c.Param("sid")
	var n int64
	if a.DB.Table("qa_sessions").Where("id=? AND project_id=?", sid, pid).Count(&n).Error != nil {
		dbError(c)
		return
	}
	if n == 0 {
		missing(c)
		return
	}
	var ms []message
	if a.DB.Table("qa_messages").Where("project_id=? AND session_id=?", pid, sid).Order("started_at,role DESC").Find(&ms).Error != nil {
		dbError(c)
		return
	}
	v := []gin.H{}
	for _, m := range ms {
		v = append(v, m.view())
	}
	response.OK(c, v)
}

var conflict = errors.New("request conflict")

func (a *API) reserve(pid string, b question, digest, tier string) (m message, replay bool, err error) {
	find := func(tx *gorm.DB) error {
		return tx.Table("qa_messages").Where("project_id=? AND client_request_id=? AND role='assistant'", pid, b.RequestID).Take(&m).Error
	}
	check := func() error {
		if m.InputHash != digest || b.Session != "" && m.SessionID != b.Session || m.Status != "completed" {
			return conflict
		}
		replay = true
		return nil
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if e := find(tx); e == nil {
			return check()
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		sid := b.Session
		now := model.Now()
		if sid == "" {
			sid = model.ID()
			runes := []rune(b.Query)
			if len(runes) > 50 {
				runes = runes[:50]
			}
			if e := tx.Exec("INSERT INTO qa_sessions(id,project_id,title,updated_at) VALUES(?,?,?,?)", sid, pid, string(runes), now).Error; e != nil {
				return e
			}
		} else {
			var n int64
			if e := tx.Table("qa_sessions").Where("id=? AND project_id=?", sid, pid).Count(&n).Error; e != nil {
				return e
			}
			if n == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		for _, role := range []string{"user", "assistant"} {
			content, status := "", "running"
			if role == "user" {
				content, status = b.Query, "completed"
			}
			id := model.ID()
			row := map[string]any{"id": id, "project_id": pid, "session_id": sid, "client_request_id": b.RequestID, "input_hash": digest, "started_at": now, "role": role, "status": status, "content": content, "model_tier": tier, "is_mock": a.Cfg.Router.Mode == "mock"}
			r := tx.Table("qa_messages").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}, {Name: "client_request_id"}, {Name: "role"}}, DoNothing: true}).Create(row)
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return conflict
			}
		}
		return find(tx)
	})
	if errors.Is(err, conflict) && find(a.DB) == nil {
		err = check()
	}
	return
}
func frame(c *gin.Context, event string, data any) error {
	b, e := json.Marshal(data)
	if e != nil {
		return e
	}
	if _, e = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, b); e == nil {
		c.Writer.Flush()
	}
	return e
}
func (a *API) qa(c *gin.Context) {
	var b question
	if c.ShouldBindJSON(&b) != nil || strings.TrimSpace(b.Query) == "" || len(b.Query) > 16000 || b.RequestID == "" || len(b.RequestID) > 128 {
		bad(c)
		return
	}
	pid := c.Param("id")
	allowed, e := a.allowed(pid, b.Scope)
	if e != nil {
		dbError(c)
		return
	}
	if !allowed {
		response.Fail(c, 403, 40301, "勾选资料不属于此课题")
		return
	}
	tier := b.Tier
	if tier == "" {
		tier = router.Classify(b.Query)
	}
	if _, ok := a.Cfg.Router.Tiers[tier]; !ok {
		bad(c)
		return
	}
	sort.Strings(b.Scope.PaperIDs)
	sort.Strings(b.Scope.NoteIDs)
	sort.Strings(b.Scope.ExperimentIDs)
	digest := hash(jsonText([]any{b.Query, b.Scope, b.Tier}))
	m, replay, e := a.reserve(pid, b, digest, tier)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		missing(c)
		return
	}
	if errors.Is(e, conflict) {
		response.Fail(c, 409, 40901, "请求号已使用或正在处理")
		return
	}
	if e != nil {
		dbError(c)
		return
	}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	if replay {
		var tr []gin.H
		_ = json.Unmarshal([]byte(m.TraceJSON), &tr)
		for _, t := range tr {
			_ = frame(c, "trace", t)
		}
		_ = frame(c, "delta", gin.H{"text": m.Content})
		_ = frame(c, "citations", gin.H{"citations": json.RawMessage(m.CitationsJSON)})
		_ = frame(c, "done", m.done())
		return
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Duration(a.Cfg.Router.Budget)*time.Second)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	var content strings.Builder
	traces := []gin.H{}
	logs := []map[string]any{}
	cites := []citation{}
	trace := func(step int, name, status, detail string, hit bool) {
		v := gin.H{"step": step, "name": name, "status": status, "detail": detail, "cache_hit": hit, "model_tier": tier}
		traces = append(traces, v)
		_ = frame(c, "trace", v)
	}
	trace(1, "任务识别", "done", tier, false)
	evidence, cached, e := a.collect(c, pid, b)
	code := 0
	trace(2, "课题检索", "done", fmt.Sprintf("可引用依据 %d 条", len(evidence)), cached)
	if e != nil {
		code = 50201
	} else {
		keys := []string{}
		for k := range evidence {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		lines := []string{}
		for _, k := range keys {
			x := evidence[k]
			lines = append(lines, "[["+k+"|"+x.Label+"]] "+x.Excerpt)
		}
		if len(lines) == 0 {
			lines = append(lines, "本轮缺少可核验的资料。")
		}
		if b.Scope.Conditions {
			var condition struct {
				GPUSpec             string
				CareerGoal          string
				MentorTopicDetail   string
				Keywords            string
				FixedAnalysisJSON   string
				LiteratureGuardJSON string
			}
			if err := a.DB.Table("planning_configs").Where("project_id=?", pid).Take(&condition).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				code = 50001
			} else {
				condLine := strings.TrimSpace("课题条件：" + condition.GPUSpec + " " + condition.CareerGoal)
				if strings.TrimSpace(condition.Keywords) != "" {
					condLine += " · 关键词：" + strings.TrimSpace(condition.Keywords)
				}
				if strings.TrimSpace(condition.MentorTopicDetail) != "" {
					condLine += " · 课题要求：" + strings.TrimSpace(condition.MentorTopicDetail)
				}
				lines = append(lines, condLine)

				var projRow struct{ ResearchQuestion string }
				_ = a.DB.Table("projects").Select("research_question").Where("id=?", pid).Take(&projRow).Error
				if strings.TrimSpace(projRow.ResearchQuestion) != "" {
					lines = append(lines, "当前已选定研究问题："+strings.TrimSpace(projRow.ResearchQuestion))
				}

				var selCand struct {
					Title        string
					Reason       string
					PlanMetaJSON string
				}
				if a.DB.Table("candidate_topics").Select("title, reason, plan_meta_json").Where("project_id=? AND is_selected=?", pid, true).Take(&selCand).Error == nil {
					lines = append(lines, "已选定课题方向："+selCand.Title+"（"+selCand.Reason+"）")
					if strings.TrimSpace(selCand.PlanMetaJSON) != "" {
						var meta service.CandidatePlanMeta
						if json.Unmarshal([]byte(selCand.PlanMetaJSON), &meta) == nil {
							if meta.WhatToResearch != "" {
								lines = append(lines, "已选课题做什么研究："+meta.WhatToResearch)
							}
							if meta.HowToResearch != "" {
								lines = append(lines, "已选课题怎么做研究："+meta.HowToResearch)
							}
							if len(meta.BaselineMethods) > 0 {
								lines = append(lines, "已选课题对照基线："+strings.Join(meta.BaselineMethods, "、"))
							}
							if len(meta.PrimaryMetrics) > 0 {
								lines = append(lines, "已选课题主指标："+strings.Join(meta.PrimaryMetrics, "、"))
							}
							if meta.QuickCheckPassCriteria != "" {
								lines = append(lines, "首轮快检通过条件："+meta.QuickCheckPassCriteria)
							}
						}
					}
				}

				// Read hidden student background analysis archive (double re-search verification, synthesis summary, Step 1 & Step 2)
				if strings.TrimSpace(condition.LiteratureGuardJSON) != "" {
					var guard service.LiteratureGuardReportDTO
					if json.Unmarshal([]byte(condition.LiteratureGuardJSON), &guard) == nil {
						if strings.TrimSpace(guard.SynthesisWhat) != "" || strings.TrimSpace(guard.SynthesisHow) != "" {
							lines = append(lines, fmt.Sprintf("隐藏选题综合摘要·做什么：%s；怎么做：%s", guard.SynthesisWhat, guard.SynthesisHow))
						}
						for _, vp := range guard.VerifiedPapers {
							lines = append(lines, fmt.Sprintf("隐藏二次复搜已核实文献[%s · %s]《%s》(%s %s)", vp.RefID, vp.VerifyStatus, vp.Title, vp.Venue, vp.Year))
						}
						for _, syn := range guard.PaperSyntheses {
							lines = append(lines, fmt.Sprintf("隐藏选题背景·文献精读[%s]《%s》方法：%s；局限：%s", syn.RefID, syn.Title, syn.CoreMethod, syn.KeyLimitation))
						}
						for _, gap := range guard.ResearchGaps {
							lines = append(lines, fmt.Sprintf("隐藏选题背景·研究空白[%s %s]：%s（推导：%s）", gap.GapID, gap.Title, gap.Analysis, gap.SuggestedDirection))
						}
					}
				}
			}
		}
		prompt := strings.Join(lines, "\n") + "\n问题：" + b.Query
		trace(3, "模型分析", "running", tier, false)
		complete := true
		sumCost := 0.0
		totalIn, totalOut := 0, 0
		for i, side := range []string{"primary", "backup"} {
			if code != 0 {
				break
			}
			if i == 1 {
				trace(3, "模型分析", "fallback", "切换同级备用通道", false)
			}
			at := time.Now()
			usage, err := a.Model.Stream(ctx, tier, side, prompt, func(s string) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				content.WriteString(s)
				return frame(c, "delta", gin.H{"text": s})
			})
			ep := a.Cfg.Router.Tiers[tier].Primary
			if i == 1 {
				ep = a.Cfg.Router.Tiers[tier].Backup
			}
			status := "ok"
			if err != nil {
				status = "failed"
			}
			log := map[string]any{"id": model.ID(), "project_id": pid, "message_id": m.ID, "call_id": m.ID, "attempt_no": i + 1, "trace_id": c.GetString("trace_id"), "scene": "qa", "model_tier": tier, "provider_used": ep.Provider, "model_name": ep.Model, "is_fallback": i == 1, "is_mock": m.IsMock, "status": status, "usage_source": "unknown", "price_version": a.Cfg.Router.Prices, "latency_ms": time.Since(at).Milliseconds()}
			if m.IsMock {
				log["usage_source"] = "mock"
				complete = false
			} else if usage != nil {
				cost := (float64(usage.In)*ep.InputPrice + float64(usage.Out)*ep.OutputPrice) / 1e6
				log["usage_source"] = "provider"
				log["tokens_in"] = usage.In
				log["tokens_out"] = usage.Out
				log["cost_cny"] = cost
				sumCost += cost
				totalIn += usage.In
				totalOut += usage.Out
			} else {
				complete = false
			}
			logs = append(logs, log)
			if err == nil {
				break
			}
			if i == 0 && content.Len() == 0 && errors.Is(err, router.ErrTemporary) && ctx.Err() == nil {
				continue
			}
			code = 50301
			break
		}
		if complete && len(logs) > 0 {
			m.CostComplete = true
			m.CostCny = &sumCost
			m.TokensIn = &totalIn
			m.TokensOut = &totalOut
		}
		if code == 0 {
			trace(3, "模型分析", "done", "模型输出结束", false)
			cites = citationsFor(content.String(), evidence)
			trace(4, "来源核对", "done", fmt.Sprintf("核对 %d 条引用", len(cites)), false)
		}
	}
	m.Status = "completed"
	if code != 0 {
		m.Status = "failed"
	}
	if ctx.Err() != nil {
		m.Status = "cancelled"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			m.Status = "failed"
		}
		code = 50301
	}
	m.LatencyMs = time.Since(start).Milliseconds()
	e = a.DB.Transaction(func(tx *gorm.DB) error {
		for _, row := range logs {
			if err := tx.Table("model_call_logs").Create(row).Error; err != nil {
				return err
			}
		}
		for i, ref := range cites {
			if ref.Kind == "paper" && ref.Verified {
				var pg struct{ Content string }
				result := tx.Table("paper_pages pg").Joins("JOIN papers p ON p.id=pg.paper_id AND p.project_id=pg.project_id").Select("pg.content").Where("p.project_id=? AND p.id=? AND pg.page_no=? AND p.index_version=? AND p.parse_status='ready' AND p.is_sample=FALSE", pid, ref.Target, ref.Page, ref.indexVersion).Limit(1).Scan(&pg)
				if result.Error != nil {
					return result.Error
				}
				cites[i].Verified = result.RowsAffected == 1 && strings.Contains(pg.Content, ref.Excerpt)
			}
		}
		values := map[string]any{"status": m.Status, "content": content.String(), "trace_json": jsonText(traces), "citations_json": jsonText(cites), "latency_ms": m.LatencyMs, "cost_complete": m.CostComplete, "cost_cny": m.CostCny, "tokens_in": m.TokensIn, "tokens_out": m.TokensOut}
		r := tx.Table("qa_messages").Where("project_id=? AND id=? AND status='running'", pid, m.ID).Updates(values)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return conflict
		}
		return tx.Table("qa_sessions").Where("id=? AND project_id=?", m.SessionID, pid).Update("updated_at", model.Now()).Error
	})
	if e != nil {
		m.Status = "failed"
		code = 50001
	}
	if m.Status == "completed" {
		_ = frame(c, "citations", gin.H{"citations": cites})
	}
	done := m.done()
	if code != 0 {
		done["code"] = code
	}
	_ = frame(c, "done", done)
}
