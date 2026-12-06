package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"researchai/internal/model"
	"researchai/internal/pkg/response"
	"researchai/internal/router"
	"researchai/internal/service"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func jsonText(v any) string { raw, _ := json.Marshal(v); return string(raw) }

type message struct {
	ErrorMessage                                                                                                                           string
	ID, ProjectID, SessionID, ClientRequestID, InputHash, StartedAt, Role, Status, Content, CitationsJSON, TraceJSON, ModelTier, ModelName string
	LatencyMs                                                                                                                              int64
	TokensIn, TokensOut                                                                                                                    *int
	CostCny                                                                                                                                *float64
	CostComplete, IsMock                                                                                                                   bool
}

func (m message) done() gin.H {
	return gin.H{
		"status":        m.Status,
		"session_id":    m.SessionID,
		"message_id":    m.ID,
		"model_tier":    m.ModelTier,
		"model_name":    m.ModelName,
		"latency_ms":    m.LatencyMs,
		"tokens_in":     m.TokensIn,
		"tokens_out":    m.TokensOut,
		"cost_cny":      m.CostCny,
		"cost_complete": m.CostComplete,
		"is_mock":       m.IsMock,
		"error_message": m.ErrorMessage,
	}
}

func (m message) view(cites []router.Citation) gin.H {
	v := m.done()
	v["id"] = m.ID
	v["role"] = m.Role
	v["client_request_id"] = m.ClientRequestID
	v["content"] = m.Content
	if cites != nil {
		v["citations"] = cites
	} else {
		v["citations"] = json.RawMessage(m.CitationsJSON)
	}
	v["trace"] = json.RawMessage(m.TraceJSON)
	v["created_at"] = m.StartedAt
	return v
}

func (a *API) sessions(c *gin.Context) {
	archived := c.Query("archived") == "true"
	v, e := rows(a.DB.Table("qa_sessions").Where("project_id=? AND deleted_at IS NULL AND archived=?", c.Param("id"), archived).Order("updated_at DESC"))
	if e != nil {
		dbError(c)
		return
	}
	response.OK(c, v)
}

func (a *API) updateSession(c *gin.Context) {
	var body struct {
		Archived *bool `json:"archived"`
	}
	if c.ShouldBindJSON(&body) != nil || body.Archived == nil {
		bad(c)
		return
	}
	r := a.DB.Table("qa_sessions").Where("project_id=? AND id=? AND deleted_at IS NULL", c.Param("id"), c.Param("sid")).Updates(map[string]any{"archived": *body.Archived, "updated_at": model.Now()})
	if r.Error != nil {
		dbError(c)
		return
	}
	if r.RowsAffected == 0 {
		missing(c)
		return
	}
	response.OK(c, gin.H{"id": c.Param("sid"), "archived": *body.Archived})
}

func (a *API) deleteSession(c *gin.Context) {
	r := a.DB.Table("qa_sessions").Where("project_id=? AND id=? AND deleted_at IS NULL", c.Param("id"), c.Param("sid")).Update("deleted_at", model.Now())
	if r.Error != nil {
		dbError(c)
		return
	}
	if r.RowsAffected == 0 {
		missing(c)
		return
	}
	response.OK(c, gin.H{"id": c.Param("sid"), "deleted": true})
}

func (a *API) messages(c *gin.Context) {
	pid, sid := c.Param("id"), c.Param("sid")
	var n int64
	if a.DB.Table("qa_sessions").Where("id=? AND project_id=? AND deleted_at IS NULL", sid, pid).Count(&n).Error != nil {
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
	missingModelIDs := make([]string, 0)
	for _, m := range ms {
		if m.Role == "assistant" && strings.TrimSpace(m.ModelName) == "" {
			missingModelIDs = append(missingModelIDs, m.ID)
		}
	}
	if len(missingModelIDs) > 0 {
		var logs []struct {
			MessageID string
			ModelName string
			AttemptNo int
		}
		_ = a.DB.Table("model_call_logs").
			Select("message_id, model_name, attempt_no").
			Where("project_id=? AND message_id IN ? AND model_name <> ''", pid, missingModelIDs).
			Order("attempt_no DESC").
			Find(&logs).Error
		byMsg := make(map[string]string, len(logs))
		for _, l := range logs {
			if _, ok := byMsg[l.MessageID]; !ok {
				byMsg[l.MessageID] = l.ModelName
			}
		}
		for i := range ms {
			if ms[i].Role == "assistant" && strings.TrimSpace(ms[i].ModelName) == "" {
				ms[i].ModelName = byMsg[ms[i].ID]
			}
		}
	}
	removedPapers, e := a.removedPaperSet(pid)
	if e != nil {
		dbError(c)
		return
	}
	v := make([]gin.H, 0, len(ms))
	for _, m := range ms {
		var cites []router.Citation
		if err := json.Unmarshal([]byte(m.CitationsJSON), &cites); err == nil {
			for i := range cites {
				if cites[i].Kind == "paper" && removedPapers[cites[i].TargetID] {
					cites[i].SourceRemoved = true
					cites[i].Verified = false
				}
			}
			v = append(v, m.view(cites))
		} else {
			v = append(v, m.view(nil))
		}
	}
	response.OK(c, v)
}

func (a *API) removedPaperSet(pid string) (map[string]bool, error) {
	var ids []string
	if err := a.DB.Table("papers").
		Where("project_id=? AND parse_status IN ('deleting','deleted')", pid).
		Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

var conflict = errors.New("request conflict")

func (a *API) reserve(pid string, b question, digest, tier, modelName string) (m message, replay bool, err error) {
	find := func(tx *gorm.DB) error {
		return tx.Table("qa_messages").Where("project_id=? AND client_request_id=? AND role='assistant'", pid, b.RequestID).Take(&m).Error
	}
	check := func(tx *gorm.DB) error {
		var n int64
		if e := tx.Table("qa_sessions").Where("id=? AND project_id=? AND deleted_at IS NULL AND archived=FALSE", m.SessionID, pid).Count(&n).Error; e != nil {
			return e
		}
		if n == 0 {
			return gorm.ErrRecordNotFound
		}
		if m.InputHash != digest || b.Session != "" && m.SessionID != b.Session || m.Status != "completed" {
			return conflict
		}
		replay = true
		return nil
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if e := find(tx); e == nil {
			return check(tx)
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
			if e := tx.Table("qa_sessions").Where("id=? AND project_id=? AND deleted_at IS NULL AND archived=FALSE", sid, pid).Count(&n).Error; e != nil {
				return e
			}
			if n == 0 {
				return gorm.ErrRecordNotFound
			}
			if regenID := strings.TrimSpace(b.RegenerateMessageID); regenID != "" {
				var prev struct {
					ID              string
					ClientRequestID string
					Status          string
				}
				if tx.Table("qa_messages").
					Select("id, client_request_id, status").
					Where("project_id=? AND session_id=? AND id=? AND role='assistant' AND status IN ('failed','cancelled')", pid, sid, regenID).
					Take(&prev).Error == nil && prev.ClientRequestID != "" {
					_ = tx.Exec("UPDATE model_call_logs SET message_id = NULL WHERE project_id = ? AND message_id = ?", pid, prev.ID).Error
					_ = tx.Table("qa_messages").
						Where("project_id=? AND session_id=? AND client_request_id=?", pid, sid, prev.ClientRequestID).
						Delete(nil).Error
				}
			}
		}
		for _, role := range []string{"user", "assistant"} {
			content, status := "", "running"
			if role == "user" {
				content, status = b.Query, "completed"
			}
			id := model.ID()
			row := map[string]any{
				"id":                id,
				"project_id":        pid,
				"session_id":        sid,
				"client_request_id": b.RequestID,
				"input_hash":        digest,
				"started_at":        now,
				"role":              role,
				"status":            status,
				"content":           content,
				"model_tier":        tier,
				"model_name":        modelName,
				"is_mock":           a.Cfg.Router.Mode == "mock",
			}
			r := tx.Table("qa_messages").Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "project_id"}, {Name: "client_request_id"}, {Name: "role"}},
				DoNothing: true,
			}).Create(row)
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
		err = check(a.DB)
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

	classifyStart := time.Now()
	cls := router.ClassifyDetailed(b.Query)
	tier := strings.TrimSpace(b.Tier)
	manualModel := strings.TrimSpace(b.Model)
	if strings.EqualFold(manualModel, "auto") {
		manualModel = ""
	}
	classifyDetail := cls.FormatReason()
	plannedModelName := ""

	if manualModel != "" {
		if a.Cfg.Router.Mode == "live" {
			baseTier := tier
			if baseTier == "" {
				baseTier = a.Cfg.ConfiguredTier(manualModel)
			}
			if _, ok := a.Cfg.Router.Tiers[baseTier]; !ok {
				baseTier = cls.Tier
			}
			ep, ok := router.ResolveLiveModel(a.Cfg, manualModel, baseTier)
			if !ok {
				response.Fail(c, 400, 40001, "所选模型未配置或当前不可用")
				return
			}
			tier = baseTier
			plannedModelName = ep.Model
			classifyDetail = fmt.Sprintf("手动指定模型：%s", ep.Model)
		} else {
			matched := false
			for _, mi := range router.AvailableModels(a.Cfg) {
				if strings.EqualFold(mi.ID, manualModel) || strings.EqualFold(mi.ModelName, manualModel) {
					matched = true
					plannedModelName = mi.ModelName
					if tier == "" && mi.Tier != "" {
						tier = mi.Tier
					}
					break
				}
			}
			if !matched {
				response.Fail(c, 400, 40001, "所选模型未配置或当前不可用")
				return
			}
			if tier == "" {
				tier = cls.Tier
			}
			classifyDetail = fmt.Sprintf("手动指定模型：%s（模拟）", plannedModelName)
		}
	} else {
		if tier != "" {
			classifyDetail = fmt.Sprintf("手动指定通道：%s", tier)
		} else {
			tier = cls.Tier
		}
	}
	if _, ok := a.Cfg.Router.Tiers[tier]; !ok {
		bad(c)
		return
	}
	if plannedModelName == "" {
		if ep := a.Cfg.Router.Tiers[tier].Primary; strings.TrimSpace(ep.Model) != "" {
			plannedModelName = strings.TrimSpace(ep.Model)
		}
	}
	classifyMS := time.Since(classifyStart).Milliseconds()

	sort.Strings(b.Scope.PaperIDs)
	sort.Strings(b.Scope.NoteIDs)
	sort.Strings(b.Scope.ExperimentIDs)
	digest := hash(jsonText([]any{b.Query, b.Scope, b.Tier, manualModel}))

	m, replay, e := a.reserve(pid, b, digest, tier, plannedModelName)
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
			t["session_id"] = m.SessionID
			t["message_id"] = m.ID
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

	// Maintain deduplicated per-step trace snapshots for clean persistence (steps 1..4).
	persistedTraces := make(map[int]gin.H, 4)
	traceOrder := []int{}
	emitTrace := func(step int, name, status, detail string, hit bool, latencyMS int64) {
		v := gin.H{
			"session_id": m.SessionID,
			"message_id": m.ID,
			"step":       step,
			"name":       name,
			"status":     status,
			"detail":     detail,
			"cache_hit":  hit,
			"model_tier": tier,
			"model_name": m.ModelName,
			"latency_ms": latencyMS,
		}
		if _, exists := persistedTraces[step]; !exists {
			traceOrder = append(traceOrder, step)
		}
		// Keep fallback badge visible in persisted history when step 3 transitioned through fallback.
		if prev, exists := persistedTraces[step]; exists && step == 3 && prev["status"] == "fallback" && status == "done" {
			v["status"] = "fallback"
		}
		persistedTraces[step] = v
		_ = frame(c, "trace", v)
	}

	emitTrace(1, "任务识别", "done", classifyDetail, false, classifyMS)

	retrieveStart := time.Now()
	needsProjectEvidence := queryRequiresProjectEvidence(b.Query)
	evidence, cached, e := a.collect(c, pid, b)
	retrieveMS := time.Since(retrieveStart).Milliseconds()
	code := 0
	var attempts []router.AttemptLog
	var cites []router.Citation
	answerText := ""

	if e != nil {
		if errors.Is(e, service.ErrRAGUnavailable) && !needsProjectEvidence {
			// RAG is down, but general math/coding/concept QA continues with non-RAG evidence (notes/experiments) or general knowledge.
			evidence = a.collectNonRAGEvidence(pid, b, needsProjectEvidence)
			e = nil
			emitTrace(2, "课题检索", "done", "文献检索暂不可用，本轮按通用知识作答", false, retrieveMS)
		} else {
			code = 50201
			m.ErrorMessage = "文献检索服务暂不可用，无法核验本课题文献资料，请稍后重试。"
			emitTrace(2, "课题检索", "done", "文献检索服务暂不可用", false, retrieveMS)
		}
	} else {
		if !needsProjectEvidence {
			// Avoid dumping unrelated notes/experiments into general queries unless they match query keywords.
			evidence = filterRelevantEvidence(b.Query, evidence)
		}
		retrieveDetail := fmt.Sprintf("可引用依据 %d 条", len(evidence))
		if len(evidence) == 0 {
			if needsProjectEvidence {
				retrieveDetail = "未命中对应课题文献或实验依据"
			} else {
				retrieveDetail = "通用问答（无需限定课题文献）"
			}
		}
		emitTrace(2, "课题检索", "done", retrieveDetail, cached, retrieveMS)
	}

	if code == 0 {
		keys := make([]string, 0, len(evidence))
		for k := range evidence {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		lines := make([]string, 0, len(keys)+4)
		for _, k := range keys {
			x := evidence[k]
			lines = append(lines, "[["+k+"|"+x.Label+"]] "+x.Excerpt)
		}
		if len(lines) == 0 && needsProjectEvidence {
			lines = append(lines, "[课题资料提示] 当前课题内未检索到匹配的文献原文或指定实验批次记录；若问题询问特定论文内容、页码或实验批次（如 E02）的具体实测数值，请如实说明当前缺少该课题记录，切勿编造数值，并可给出通用研究方法建议。")
		}
		if b.Scope.Conditions && (needsProjectEvidence || len(evidence) > 0) {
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

		if code == 0 {
			prompt := b.Query
			if len(lines) > 0 {
				prompt = strings.Join(lines, "\n") + "\n问题：" + b.Query
			}
			history := a.loadSessionChatHistory(pid, m.SessionID, b.RequestID)
			modelDisplay := m.ModelName
			if modelDisplay == "" {
				modelDisplay = tier
			}
			emitTrace(3, "模型分析", "running", fmt.Sprintf("调用模型 %s", modelDisplay), false, 0)

			engine := a.engine()
			msgID := m.ID
			dispatchRes := engine.DispatchStream(
				ctx,
				router.DispatchRequest{
					ProjectID:  pid,
					CallID:     m.ID,
					MessageID:  &msgID,
					TraceID:    c.GetString("trace_id"),
					Scene:      "qa",
					Tier:       tier,
					ModelID:    manualModel,
					History:    history,
					UserPrompt: prompt,
					OnKeepAlive: func() {
						_, _ = fmt.Fprint(c.Writer, ": keepalive\n\n")
						c.Writer.Flush()
					},
				},
				func() {
					bModel := a.Cfg.Router.Tiers[tier].Backup.Model
					if strings.TrimSpace(bModel) != "" {
						m.ModelName = strings.TrimSpace(bModel)
						emitTrace(3, "模型分析", "fallback", fmt.Sprintf("主通道异常，已切换备用模型 %s", m.ModelName), false, 0)
					} else {
						emitTrace(3, "模型分析", "fallback", "主通道异常，已切换同级备用通道", false, 0)
					}
				},
				func(s string) error {
					return frame(c, "delta", gin.H{"text": s})
				},
			)
			answerText = dispatchRes.Text
			attempts = dispatchRes.Attempts
			if strings.TrimSpace(dispatchRes.ModelName) != "" {
				m.ModelName = strings.TrimSpace(dispatchRes.ModelName)
			}
			m.IsMock = dispatchRes.IsMock
			m.CostComplete = dispatchRes.CostComplete
			m.CostCny = dispatchRes.CostCNY
			m.TokensIn = dispatchRes.TokensIn
			m.TokensOut = dispatchRes.TokensOut

			if dispatchRes.Err != nil {
				code = 50301
				m.ErrorMessage = "模型连接中断，已保留部分回答，请重新生成。"
				if strings.Contains(dispatchRes.Err.Error(), "selected model unavailable") {
					m.ErrorMessage = "当前选定的模型不可用，请切换模型或改用自动选择后重试。"
				} else if strings.Contains(dispatchRes.Err.Error(), "invalid stream JSON") {
					m.ErrorMessage = "模型返回了无效的流式数据，请重新生成。"
				} else if strings.Contains(dispatchRes.Err.Error(), "length") {
					m.ErrorMessage = "模型输出达到长度限制，回答未完成，请缩小问题范围后重试。"
				}
				emitTrace(3, "模型分析", "failed", m.ErrorMessage, false, dispatchRes.LatencyMS)
			} else {
				step3Detail := "模型输出结束"
				if m.ModelName != "" {
					step3Detail = fmt.Sprintf("%s 生成完成", m.ModelName)
				}
				if dispatchRes.UsedFallback {
					if m.ModelName != "" {
						step3Detail = fmt.Sprintf("备用模型 %s 生成完成", m.ModelName)
					} else {
						step3Detail = "备用通道生成完成"
					}
				}
				emitTrace(3, "模型分析", "done", step3Detail, false, dispatchRes.LatencyMS)

				verifyStart := time.Now()
				parsed := router.ParseCitations(answerText, evidence)
				verified, verErr := router.VerifyCitations(ctx, a.DB, a.evidenceService(), pid, parsed)
				verifyMS := time.Since(verifyStart).Milliseconds()
				if verErr != nil {
					code = 50001
				} else {
					cites = verified
					unverifiedCount := 0
					for _, ref := range cites {
						if !ref.Verified {
							unverifiedCount++
						}
					}
					verifyDetail := fmt.Sprintf("核对 %d 条引用", len(cites))
					if unverifiedCount > 0 {
						verifyDetail = fmt.Sprintf("核对 %d 条引用（含 %d 条待核实）", len(cites), unverifiedCount)
					}
					emitTrace(4, "来源核对", "done", verifyDetail, false, verifyMS)
				}
			}
		}
	}

	m.Status = "completed"
	if code != 0 {
		m.Status = "failed"
	}
	if ctx.Err() != nil {
		m.Status = "cancelled"
		if m.ErrorMessage == "" {
			m.ErrorMessage = "已手动停止生成（已保留已输出内容）"
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			m.Status = "failed"
			m.ErrorMessage = "本轮生成超时，已保留部分回答，请重新生成。"
		}
		code = 50301
	}
	m.LatencyMs = time.Since(start).Milliseconds()

	finalTraces := make([]gin.H, 0, len(traceOrder))
	for _, step := range traceOrder {
		finalTraces = append(finalTraces, persistedTraces[step])
	}
	if cites == nil {
		cites = []router.Citation{}
	}

	e = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := router.PersistAttemptLogs(tx, attempts); err != nil {
			return err
		}
		// Final transactional re-verification to guard against concurrent deletion during generation.
		// Always bind the evidence service to tx rather than outer a.DB to avoid SQLite MaxOpenConns(1) deadlocks.
		if m.Status == "completed" && len(cites) > 0 {
			rechecked, err := router.VerifyCitations(context.Background(), tx, a.evidenceServiceForTx(tx), pid, cites)
			if err != nil {
				return err
			}
			cites = rechecked
		}
		values := map[string]any{
			"error_message":  m.ErrorMessage,
			"status":         m.Status,
			"content":        answerText,
			"trace_json":     jsonText(finalTraces),
			"citations_json": jsonText(cites),
			"model_name":     m.ModelName,
			"is_mock":        m.IsMock,
			"latency_ms":     m.LatencyMs,
			"cost_complete":  m.CostComplete,
			"cost_cny":       m.CostCny,
			"tokens_in":      m.TokensIn,
			"tokens_out":     m.TokensOut,
		}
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

func queryRequiresProjectEvidence(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	keywords := []string{
		"论文", "文献", "页码", "第", "页", "p.", "pa", "pb", "pc",
		"实验", "e01", "e02", "e03", "e04", "e05", "m01", "m02",
		"笔记", "批注", "本课题", "我的课题", "课题里", "课题中", "已上传",
		"可核验", "断网演练", "引用", "原文", "阶段报告", "排期", "消融结果", "对照结果",
	}
	for _, kw := range keywords {
		if kw == "第" {
			if strings.Contains(q, "第") && strings.Contains(q, "页") {
				return true
			}
			continue
		}
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

func filterRelevantEvidence(query string, evidence map[string]router.Citation) map[string]router.Citation {
	if len(evidence) == 0 {
		return evidence
	}
	q := strings.ToLower(strings.TrimSpace(query))
	kept := make(map[string]router.Citation)
	for k, c := range evidence {
		if c.Kind == "paper" {
			// Paper hits already came from RAG semantic/BM25 similarity search; keep if high-overlap.
			kept[k] = c
			continue
		}
		// Only attach notes/experiments to general queries when query mentions part of their label/code.
		labelLower := strings.ToLower(c.Label)
		for _, part := range strings.Fields(labelLower) {
			if len([]rune(part)) >= 2 && strings.Contains(q, part) {
				kept[k] = c
				break
			}
		}
	}
	return kept
}

func (a *API) collectNonRAGEvidence(pid string, b question, includeAll bool) map[string]router.Citation {
	evidence := map[string]router.Citation{}
	if len(b.Scope.NoteIDs) > 0 {
		var notes []struct{ ID, Title, Observation string }
		if a.DB.Table("notes").Where("project_id=? AND id IN ?", pid, b.Scope.NoteIDs).Find(&notes).Error == nil {
			for _, n := range notes {
				evidence["note:"+n.ID] = router.Citation{
					Kind: "note", TargetID: n.ID, Label: n.Title, Excerpt: n.Observation, Verified: true,
				}
			}
		}
	}
	if len(b.Scope.ExperimentIDs) > 0 {
		var exps []struct{ ID, ExpCode, VersionTag, Summary string }
		if a.DB.Table("experiments").Where("project_id=? AND id IN ?", pid, b.Scope.ExperimentIDs).Find(&exps).Error == nil {
			for _, x := range exps {
				evidence["exp:"+x.ID+":"+x.VersionTag] = router.Citation{
					Kind: "experiment", TargetID: x.ID, Label: "实验 " + x.ExpCode + " " + x.VersionTag,
					VersionTag: x.VersionTag, Excerpt: x.Summary, Verified: true,
				}
			}
		}
	}
	if !includeAll {
		return filterRelevantEvidence(b.Query, evidence)
	}
	return evidence
}

func (a *API) loadSessionChatHistory(pid, sid, excludeReqID string) []router.ChatMessage {
	if strings.TrimSpace(sid) == "" {
		return nil
	}
	var rows []struct {
		Role    string
		Content string
	}
	if a.DB.Table("qa_messages").
		Select("role, content").
		Where("project_id=? AND session_id=? AND client_request_id<>? AND status='completed' AND content<>''", pid, sid, excludeReqID).
		Order("started_at ASC, role DESC").
		Find(&rows).Error != nil || len(rows) == 0 {
		return nil
	}
	if len(rows) > 10 {
		rows = rows[len(rows)-10:]
	}
	const maxTotalRunes = 6000
	total := 0
	trimmed := make([]router.ChatMessage, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		text := strings.TrimSpace(rows[i].Content)
		runes := []rune(text)
		if len(runes) > 1500 {
			text = string(runes[:1500]) + "…"
			runes = []rune(text)
		}
		if total+len(runes) > maxTotalRunes && len(trimmed) >= 2 {
			break
		}
		total += len(runes)
		trimmed = append(trimmed, router.ChatMessage{Role: rows[i].Role, Content: text})
	}
	for l, r := 0, len(trimmed)-1; l < r; l, r = l+1, r-1 {
		trimmed[l], trimmed[r] = trimmed[r], trimmed[l]
	}
	return trimmed
}
