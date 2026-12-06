package router

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"researchai/internal/config"
	"researchai/internal/service"
)

// ModelInfo describes a selectable AI model exposed to the frontend studio.
type ModelInfo struct {
	ID        string `json:"id"`
	ModelName string `json:"model_name"`
	Label     string `json:"label"`
	Provider  string `json:"provider"`
	Tier      string `json:"tier"`
	Specialty string `json:"specialty"`
	Mode      string `json:"mode"` // "live" | "simulated"
	Endpoint  string `json:"endpoint"`
	IsDefault bool   `json:"is_default"`
}

// ChatMessage matches the OpenAI Chat Completions message shape.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// MockChatRequest matches the OpenAI Chat Completions request payload.
type MockChatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

// MockChatResponse matches the OpenAI non-streaming Chat Completions response payload.
type MockChatResponse struct {
	ID        string `json:"id"`
	Object    string `json:"object"`
	Created   int64  `json:"created"`
	Model     string `json:"model"`
	Simulated bool   `json:"simulated"`
	Choices   []struct {
		Index        int         `json:"index"`
		Message      ChatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

const MockChatEndpointPath = "/api/v1/ai/mock-chat/completions"

type modelProfile struct {
	ID           string
	Label        string
	Provider     string
	Tier         string
	Specialty    string
	TagPrefix    string
	AngleSummary string
	IsDefault    bool
}

var catalogProfiles = []modelProfile{
	{
		ID:           "deepseek-chat",
		Label:        "DeepSeek-V3 · 通用综合",
		Provider:     "deepseek",
		Tier:         "light",
		Specialty:    "均衡高效，适合课题构思、方向对比与常规阶段规划",
		TagPrefix:    "DeepSeek-V3",
		AngleSummary: "均衡兼顾问题切口、单卡可执行性与开题节奏",
		IsDefault:    true,
	},
	{
		ID:           "deepseek-reasoner",
		Label:        "DeepSeek-R1 · 逻辑推理",
		Provider:     "deepseek",
		Tier:         "reasoning",
		Specialty:    "侧重因果假设推导、单变量控制与消融论证严谨性",
		TagPrefix:    "DeepSeek-R1",
		AngleSummary: "强逻辑归因与可证伪实验假设设计",
	},
	{
		ID:           "qwen-long",
		Label:        "通义千问 Long · 文献综述",
		Provider:     "qwen",
		Tier:         "long_context",
		Specialty:    "擅长串联多篇文献局限、数据集口径与长上下文条件",
		TagPrefix:    "Qwen-Long",
		AngleSummary: "紧扣课题内文献局限与多篇对照空白",
	},
	{
		ID:           "qwen-max",
		Label:        "通义千问 Max · 综合分析",
		Provider:     "qwen",
		Tier:         "reasoning",
		Specialty:    "兼顾学术创新深度、风险评估与多维度权衡",
		TagPrefix:    "Qwen-Max",
		AngleSummary: "创新性与风险边界并重的系统规划",
	},
	{
		ID:           "qwen-coder-plus",
		Label:        "通义千问 Coder · 实验脚本",
		Provider:     "qwen",
		Tier:         "code",
		Specialty:    "侧重基线代码复现、延迟压测、评测脚本与工程部署",
		TagPrefix:    "Qwen-Coder",
		AngleSummary: "以可复现代码基线与量化性能压测为核心",
	},
	{
		ID:           "qwen-turbo",
		Label:        "通义千问 Turbo · 轻量敏捷",
		Provider:     "qwen",
		Tier:         "light",
		Specialty:    "快速收敛精简里程碑与最小可行验证方案（MVP）",
		TagPrefix:    "Qwen-Turbo",
		AngleSummary: "精简高效、快速验证最小可行闭环",
	},
}

func lookupModelProfile(modelID string) (modelProfile, bool) {
	for _, p := range catalogProfiles {
		if strings.EqualFold(p.ID, modelID) {
			return p, true
		}
	}
	return modelProfile{}, false
}

func findModelProfile(modelID string) modelProfile {
	id := strings.TrimSpace(modelID)
	if id == "" {
		return catalogProfiles[0]
	}
	if profile, ok := lookupModelProfile(id); ok {
		return profile
	}
	return modelProfile{ID: id, Label: id, Tier: "light", TagPrefix: id, AngleSummary: "按课题条件制定可验证方案"}
}

// ResolveModelTier maps a built-in model ID to its router tier.
func ResolveModelTier(modelID string) string {
	return findModelProfile(modelID).Tier
}

// AvailableModels returns each selectable model with the mode used for an explicit request.
func AvailableModels(cfg config.Config) []ModelInfo {
	profiles := append([]modelProfile(nil), catalogProfiles...)
	modelNames := make(map[string]bool, len(profiles)+len(cfg.Router.Models))
	for _, p := range profiles {
		modelNames[p.ID] = true
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Router.Models)) {
		if _, known := lookupModelProfile(id); !known {
			profiles = append(profiles, findModelProfile(id))
		}
		modelNames[id] = true
		if entry := cfg.Router.Models[id]; entry.Configured() {
			modelNames[strings.ToLower(entry.Model)] = true
		}
	}
	if cfg.Router.Mode == "live" {
		for _, tier := range slices.Sorted(maps.Keys(cfg.Router.Tiers)) {
			pair := cfg.Router.Tiers[tier]
			for _, ep := range []config.Endpoint{pair.Primary, pair.Backup} {
				id := strings.ToLower(ep.Model)
				if ep.Configured() && !modelNames[id] && ep.Model != cfg.DeepSeek.ChatModel && ep.Model != cfg.DeepSeek.ReasonerModel {
					profiles = append(profiles, modelProfile{ID: id, Label: ep.Model, Tier: cfg.ConfiguredTier(id)})
					modelNames[id] = true
				}
			}
		}
	}
	out := make([]ModelInfo, 0, len(profiles))
	defaultIndex, firstLive, liveDefault := -1, -1, -1
	for _, p := range profiles {
		if entry, configured := cfg.Router.Models[p.ID]; configured {
			p.Provider, p.Tier = entry.Provider, entry.Tier
			if entry.Label != "" {
				p.Label = entry.Label
			}
		}
		info := ModelInfo{
			ID: p.ID, ModelName: p.ID, Label: p.Label, Provider: p.Provider, Tier: p.Tier, Specialty: p.Specialty,
			Mode: "simulated", Endpoint: MockChatEndpointPath,
		}
		if ep, ok := resolveLiveEndpoint(cfg, p.ID, p.Tier); ok {
			info.Mode, info.Provider, info.Endpoint = "live", ep.Provider, ""
			if ep.Model != "" {
				info.ModelName = ep.Model
			}
			if ep.Model != "" && !strings.EqualFold(ep.Model, p.ID) {
				info.Label = p.Label + " · " + ep.Model
			}
			if firstLive == -1 {
				firstLive = len(out)
			}
			if liveDefault == -1 && sameModelTarget(ep, cfg.Router.Tiers["light"].Primary) {
				liveDefault = len(out)
			}
		} else if cfg.Profile == "production" {
			continue
		}
		if p.IsDefault {
			defaultIndex = len(out)
		}
		out = append(out, info)
	}
	if liveDefault >= 0 {
		defaultIndex = liveDefault
	} else if firstLive >= 0 && (defaultIndex < 0 || out[defaultIndex].Mode != "live") {
		defaultIndex = firstLive
	}
	if defaultIndex >= 0 {
		out[defaultIndex].IsDefault = true
	}
	return out
}

// ResolveLiveModel resolves an explicit model ID or model name against live router configuration.
func ResolveLiveModel(cfg config.Config, modelID, tier string) (config.Endpoint, bool) {
	return resolveLiveEndpoint(cfg, modelID, tier)
}

func resolveLiveEndpoint(cfg config.Config, modelID, tier string) (config.Endpoint, bool) {
	if cfg.Router.Mode != "live" {
		return config.Endpoint{}, false
	}
	id := strings.ToLower(strings.TrimSpace(modelID))
	pair := cfg.Router.Tiers[tier]
	if id == "" {
		return pair.Primary, pair.Primary.Configured()
	}
	if entry, ok := cfg.Router.Models[id]; ok && entry.Configured() {
		return entry.Endpoint, true
	}
	for _, tier := range append([]string{tier}, slices.Sorted(maps.Keys(cfg.Router.Tiers))...) {
		pair := cfg.Router.Tiers[tier]
		for _, ep := range []config.Endpoint{pair.Primary, pair.Backup} {
			if ep.Configured() && strings.EqualFold(ep.Model, id) {
				return ep, true
			}
		}
	}
	// Keep the public DeepSeek IDs stable when the configured upstream names differ.
	if cfg.DeepSeek.APIKey != "" {
		ep := config.Endpoint{Provider: "deepseek", BaseURL: cfg.DeepSeek.BaseURL, Key: cfg.DeepSeek.APIKey}
		switch id {
		case "deepseek-chat":
			ep.Model, ep.InputPrice, ep.OutputPrice = cfg.DeepSeek.ChatModel, 2, 8
		case "deepseek-reasoner":
			ep.Model, ep.InputPrice, ep.OutputPrice = cfg.DeepSeek.ReasonerModel, 4, 16
		}
		if ep.Configured() {
			return ep, true
		}
	}
	return config.Endpoint{}, false
}

func extractSection(text, header string) string {
	idx := strings.Index(text, header)
	if idx < 0 {
		return ""
	}
	rest := text[idx+len(header):]
	rest = strings.TrimLeft(rest, "\r\n ")
	if next := strings.Index(rest, "\n【"); next >= 0 {
		rest = rest[:next]
	}
	return strings.TrimSpace(rest)
}

func extractFieldValue(text, prefix string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return ""
}

func trimToRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

var (
	countRe       = regexp.MustCompile(`(?:自主生成|制定|推导(?:出)?|推导并生成|生成|推荐|candidates\s*包含)\s*(\d+)\s*(?:个|套|项)`)
	totalWeeksRe  = regexp.MustCompile(`总周期约\s*(\d+)\s*周`)
	paperCodeRe   = regexp.MustCompile(`论文[A-Za-z0-9]+`)
	anchorPageRe  = regexp.MustCompile(`\[(论文[A-Za-z0-9]+),\s*p\.(\d+)\]`)
	doneStageRe   = regexp.MustCompile(`-\s+([A-Za-z0-9]+)\s+\[done\]\s+([^（\n]+)（([^）\n]+)）：([^\n]*)`)
	quotedTopicRe = regexp.MustCompile(`「([^」]{2,36})」`)
	paperMarkerRe = regexp.MustCompile(`\[\[paper:[^\]]+\]\]`)
	expMarkerRe   = regexp.MustCompile(`\[\[exp:[^\]]+\]\]`)
)

func extractCoreTopicPhrase(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if m := quotedTopicRe.FindStringSubmatch(trimmed); len(m) >= 2 {
		return trimToRunes(m[1], 18)
	}
	trimmed = strings.TrimPrefix(trimmed, "子问题细化：")
	trimmed = strings.TrimPrefix(trimmed, "围绕")
	trimmed = strings.TrimPrefix(trimmed, "面向")
	return trimToRunes(trimmed, 18)
}

func parseIntMatch(re *regexp.Regexp, text string, def, lo, hi int) int {
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return def
	}
	v, err := strconv.Atoi(m[1])
	if err != nil {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func simulateProjectIdeationJSON(prof modelProfile, prompt string) string {
	count := parseIntMatch(countRe, prompt, 3, 1, 4)
	req := extractSection(prompt, "【用户需求与研究构想】")
	if req == "" {
		req = prompt
	}
	topic := trimToRunes(req, 32)
	field := extractFieldValue(prompt, "期望学科方向：")
	if field == "" {
		field = "人工智能 · 应用研究"
	}
	gpu := extractFieldValue(prompt, "现有算力条件：")
	if gpu == "" {
		gpu = "RTX 4090 (24GB) × 1"
	}
	goal := extractFieldValue(prompt, "毕业发展目标：")
	if goal == "" {
		goal = "算法工程就业"
	}
	mode := extractFieldValue(prompt, "导师选题模式：")
	switch mode {
	case "fixed", "multiple", "scoped", "open":
	default:
		mode = "open"
	}

	type cand struct {
		Title     string `json:"title"`
		SourceTag string `json:"source_tag"`
		Reason    string `json:"reason"`
	}
	type ds struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	type proposal struct {
		Name              string `json:"name"`
		Field             string `json:"field"`
		ResearchQuestion  string `json:"research_question"`
		MentorMode        string `json:"mentor_mode"`
		GPUSpec           string `json:"gpu_spec"`
		CareerGoal        string `json:"career_goal"`
		DegreeReq         string `json:"degree_req"`
		SkillFocus        string `json:"skill_focus"`
		Rationale         string `json:"rationale"`
		SuggestedDatasets []ds   `json:"suggested_datasets"`
		InitialCandidates []cand `json:"initial_candidates"`
	}

	all := []proposal{
		{
			Name:             fmt.Sprintf("面向「%s」的轻量化高效建模与单卡验证研究", topic),
			Field:            field,
			ResearchQuestion: fmt.Sprintf("在 %s 受限算力下，针对「%s」设计的轻量化策略能否在保持核心准确率的同时显著降低推理耗时？", gpu, topic),
			MentorMode:       mode,
			GPUSpec:          gpu,
			CareerGoal:       goal,
			DegreeReq:        "学位论文、可复现评测脚本与消融实验对照表",
			SkillFocus:       "基线复现、效率压缩、单变量消融、延迟压测",
			Rationale:        fmt.Sprintf("[%s · %s] 直接围绕你的研究构想「%s」构建单卡可闭环的量化对比主线，周期可控且产出直观。", prof.TagPrefix, prof.AngleSummary, topic),
			SuggestedDatasets: []ds{
				{Name: "领域公开标准基准集（主实验）", Status: "ready"},
				{Name: "扩展场景鲁棒性子集（待确认）", Status: "pending"},
			},
			InitialCandidates: []cand{
				{
					Title:     fmt.Sprintf("基于结构裁剪与蒸馏的「%s」低延迟优化", topic),
					SourceTag: prof.TagPrefix + " · 工程落地向",
					Reason:    fmt.Sprintf("适配 %s 单卡环境，评价指标清晰，便于形成系统性能对比。", gpu),
				},
				{
					Title:     fmt.Sprintf("针对「%s」难例样本的动态路由与误差分析", topic),
					SourceTag: prof.TagPrefix + " · 难例改进向",
					Reason:    "从典型失误样本切入，易于拆分单变量消融与统计显著性检验。",
				},
			},
		},
		{
			Name:             fmt.Sprintf("「%s」中的跨场景泛化与不确定性约束机制研究", topic),
			Field:            field,
			ResearchQuestion: fmt.Sprintf("面对分布偏移与难例退化，引入不确定性约束能否显著提升「%s」的跨场景鲁棒性？", topic),
			MentorMode:       mode,
			GPUSpec:          gpu,
			CareerGoal:       "学术深造",
			DegreeReq:        "高水平会议/期刊论文初稿与完整开源代码",
			SkillFocus:       "假设推导、跨数据集泛化、不确定性建模、显著性检验",
			Rationale:        fmt.Sprintf("[%s] 强化理论动机与可证伪研究假设，在 %s 上即可完成多基准对照，适合冲刺学术成果。", prof.TagPrefix, gpu),
			SuggestedDatasets: []ds{
				{Name: "源域公开标准数据集", Status: "ready"},
				{Name: "跨场景目标域测试集", Status: "ready"},
			},
			InitialCandidates: []cand{
				{
					Title:     fmt.Sprintf("不确定性感知的「%s」跨场景自适应框架", topic),
					SourceTag: prof.TagPrefix + " · 学术创新向",
					Reason:    "理论切口扎实，无需多卡集群即可验证方法有效性。",
				},
				{
					Title:     fmt.Sprintf("「%s」多维控制变量评测基准与误差归因", topic),
					SourceTag: prof.TagPrefix + " · 评测分析向",
					Reason:    "先统一评价口径并沉淀诊断脚本，为后续方法创新提供扎实基线。",
				},
			},
		},
		{
			Name:             fmt.Sprintf("融合领域先验的「%s」少样本可解释协同方法研究", topic),
			Field:            field,
			ResearchQuestion: fmt.Sprintf("在标注样本受限场景下，显式引入领域先验能否同时改善「%s」的准确率与决策可解释性？", topic),
			MentorMode:       mode,
			GPUSpec:          gpu,
			CareerGoal:       goal,
			DegreeReq:        "学位论文、原型演示系统与案例溯源分析",
			SkillFocus:       "先验知识融合、少样本微调、可解释性评测、系统原型",
			Rationale:        fmt.Sprintf("[%s] 兼顾实用场景痛点与可视化演示效果，小样本条件下对数据与算力友好，适合答辩呈现。", prof.TagPrefix),
			SuggestedDatasets: []ds{
				{Name: "公开少样本评测集", Status: "ready"},
				{Name: "课题组领域标注语料（授权核实中）", Status: "pending"},
			},
			InitialCandidates: []cand{
				{
					Title:     fmt.Sprintf("领域先验提示引导的「%s」少样本适配", topic),
					SourceTag: prof.TagPrefix + " · 少样本向",
					Reason:    "训练开销可控，能快速跑通从数据构建到案例分析的完整闭环。",
				},
			},
		},
		{
			Name:              fmt.Sprintf("面向「%s」的自动化评测管线与参数敏感性研究", topic),
			Field:             field,
			ResearchQuestion:  fmt.Sprintf("不同超参数与输入粒度如何系统性影响「%s」的精度-效率前沿？", topic),
			MentorMode:        mode,
			GPUSpec:           gpu,
			CareerGoal:        goal,
			DegreeReq:         "自动化基准代码仓库与学位论文",
			SkillFocus:        "自动化基准脚本、参数敏感性分析、可视化对比",
			Rationale:         fmt.Sprintf("[%s] 先建立高可复现工程评测框架，再定位帕累托最优改进点，稳健性强。", prof.TagPrefix),
			SuggestedDatasets: []ds{{Name: "标准开源基准集", Status: "ready"}},
			InitialCandidates: []cand{
				{
					Title:     fmt.Sprintf("「%s」精度-延迟帕累托前沿自动化寻优", topic),
					SourceTag: prof.TagPrefix + " · 工程基准向",
					Reason:    "高度可复现，适合工程实践导向的硕士学位论文。",
				},
			},
		},
	}

	if count < len(all) {
		all = all[:count]
	}
	b, _ := json.Marshal(all)
	return string(b)
}

func simulateCandidatesJSON(prof modelProfile, prompt string) string {
	count := parseIntMatch(countRe, prompt, 3, 1, 5)
	extraReq := extractSection(prompt, "【学生补充诉求】")
	projName := extractFieldValue(prompt, "课题名称：")
	gpu := extractFieldValue(prompt, "算力设备：")
	if gpu == "" {
		gpu = "当前显卡"
	}
	mentorMode := extractFieldValue(prompt, "导师模式：")
	mentorScope := extractFieldValue(prompt, "导师课题/范围说明：")
	keywords := extractFieldValue(prompt, "研究关键词：")
	targetTrackRaw := extractFieldValue(prompt, "目标侧重方向：")
	isAcademic := strings.HasPrefix(strings.ToLower(targetTrackRaw), "academic")

	rawPapers := paperCodeRe.FindAllString(prompt, -1)
	uniqPapers := make([]string, 0, len(rawPapers))
	seenPaper := map[string]bool{}
	for _, p := range rawPapers {
		if !seenPaper[p] {
			seenPaper[p] = true
			uniqPapers = append(uniqPapers, p)
		}
	}
	paperRef := "课题现有文献"
	if len(uniqPapers) >= 2 {
		paperRef = uniqPapers[0] + "/" + uniqPapers[1]
	} else if len(uniqPapers) == 1 {
		paperRef = uniqPapers[0]
	}

	existingSec := extractSection(prompt, "【已有候选研究方向（请避免重复）】")

	customPrompt := strings.TrimSpace(extraReq)
	if strings.HasPrefix(customPrompt, "请综合课题内文献局限") ||
		strings.HasPrefix(customPrompt, "请严格按「①") ||
		strings.HasPrefix(customPrompt, "题目已确定为") {
		customPrompt = ""
	}

	var focus string
	switch {
	case mentorMode == "scoped" && mentorScope != "":
		focus = trimToRunes(mentorScope, 28)
	case customPrompt != "":
		focus = trimToRunes(customPrompt, 24)
	case mentorScope != "":
		focus = trimToRunes(mentorScope, 26)
	case keywords != "":
		focus = trimToRunes(keywords, 24)
	case projName != "":
		focus = trimToRunes(projName, 20)
	default:
		focus = "核心研究主线"
	}
	kwNote := ""
	if keywords != "" && !strings.Contains(focus, keywords) {
		kwNote = fmt.Sprintf("（结合关键词：%s）", trimToRunes(keywords, 18))
	}

	isMethodMode := mentorMode == "fixed" || strings.Contains(prompt, "【硬性限制：已指定课题模式")
	prefix := ""

	type candItem struct {
		Title                string   `json:"title"`
		CandidateKind        string   `json:"candidate_kind,omitempty"`
		LockedTopicTitle     string   `json:"locked_topic_title,omitempty"`
		SourceTag            string   `json:"source_tag"`
		DerivedFromGap       string   `json:"derived_from_gap,omitempty"`
		WhatToResearch       string   `json:"what_to_research,omitempty"`
		HowToResearch        string   `json:"how_to_research,omitempty"`
		InnovationPoint      string   `json:"innovation_point,omitempty"`
		FeasibilityRationale string   `json:"feasibility_rationale,omitempty"`
		QuickCheckHint       string   `json:"quick_check_hint,omitempty"`
		CitedPapers          []string `json:"cited_papers,omitempty"`
		Reason               string   `json:"reason"`
		ScopeBasis           string   `json:"scope_basis,omitempty"`
		ScoreMeaning         float64  `json:"score_meaning"`
		ScoreInnovation      float64  `json:"score_innovation"`
		ScoreFeasibility     float64  `json:"score_feasibility,omitempty"`
	}

	var pool []candItem
	if isMethodMode {
		lockedTopic := mentorScope
		if lockedTopic == "" {
			lockedTopic = extractFieldValue(prompt, "当前已选定主线方向：")
		}
		if lockedTopic == "" {
			lockedTopic = extractFieldValue(prompt, "当前研究问题：")
		}
		if lockedTopic == "" {
			lockedTopic = projName
		}
		topicShort := trimToRunes(lockedTopic, 20)
		if isAcademic {
			tagBase := prof.TagPrefix + " · 方法适配推荐 · 学术机理向"
			pool = []candItem{
				{
					Title:            fmt.Sprintf("方法方案一：基于置信度分差门控与单变量因果解耦的实现架构（实现「%s」）", topicShort),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        tagBase + " · " + paperRef,
					Reason:           fmt.Sprintf("高度契合既定题目「%s」与关键词，吸收 %s 架构并在 %s 上设计可证伪门控模块，目标契合度与文献匹配度最高。", topicShort, paperRef, gpu),
					ScoreMeaning:     4.8,
					ScoreInnovation:  4.7,
				},
				{
					Title:            fmt.Sprintf("方法方案二：结合跨粒度知识蒸馏与难例自适应重加权的实现方法（实现「%s」）", topicShort),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        tagBase + " · 文献融合路线",
					Reason:           fmt.Sprintf("融合上传文献与外部检索文献的蒸馏范式，专门缓解「%s」在复杂长尾样本上的掉点问题。", topicShort),
					ScoreMeaning:     4.6,
					ScoreInnovation:  4.6,
				},
				{
					Title:            fmt.Sprintf("方法方案三：引入结构先验正则约束的少样本表征对齐方法（实现「%s」）", topicShort),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        tagBase + " · 先验正则路线",
					Reason:           fmt.Sprintf("针对 %s 单卡与受限样本条件引入结构先验项，训练稳定且可解释性强。", gpu),
					ScoreMeaning:     4.5,
					ScoreInnovation:  4.6,
				},
			}
		} else {
			tagBase := prof.TagPrefix + " · 方法适配推荐 · 工程落地方案"
			pool = []candItem{
				{
					Title:            fmt.Sprintf("方法方案一：轻量门控预筛 + 动态候选窗口裁剪两阶段实现方法（实现「%s」）", topicShort),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        tagBase + " · " + paperRef,
					Reason:           fmt.Sprintf("紧扣既定课题「%s」，结合 %s 基线与动态候选裁剪，在 %s 单卡上实现精度与低延迟最优平衡。", topicShort, paperRef, gpu),
					ScoreMeaning:     4.8,
					ScoreInnovation:  4.5,
				},
				{
					Title:            fmt.Sprintf("方法方案二：6层交叉蒸馏压缩 + FP16/8-bit 批处理推理加速方法（实现「%s」）", topicShort),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        tagBase + " · 低显存加速路线",
					Reason:           fmt.Sprintf("吸收相关文献蒸馏压缩方案并配合半精度批处理管线，显存与吞吐高度适配 %s。", gpu),
					ScoreMeaning:     4.6,
					ScoreInnovation:  4.4,
				},
				{
					Title:            fmt.Sprintf("方法方案三：高频特征缓存 + 难例分层回退协同实现方法（实现「%s」）", topicShort),
					CandidateKind:    "method",
					LockedTopicTitle: lockedTopic,
					SourceTag:        tagBase + " · 稳健工程路线",
					Reason:           "简单样本低延迟快速直出、难例精细重算，工程容错率高且易于落地验证。",
					ScoreMeaning:     4.5,
					ScoreInnovation:  4.3,
				},
			}
		}
	} else if isAcademic {
		tagBase := prof.TagPrefix + " · 学术深造向"
		pool = []candItem{
			{
				Title:           fmt.Sprintf("%s基于因果误差分解的「%s」单变量消融与机制研究", prefix, focus),
				SourceTag:       tagBase + " · " + paperRef,
				Reason:          fmt.Sprintf("针对 %s 暴露的耦合变量问题，严格剥离各子模块的独立因果贡献，并在 %s 上补充配对统计显著性检验。", paperRef, gpu),
				ScoreMeaning:    4.7,
				ScoreInnovation: 4.6,
			},
			{
				Title:           fmt.Sprintf("%s分布偏移下「%s」的不确定性感知自适应门控建模", prefix, focus),
				SourceTag:       tagBase + " · 理论建模",
				Reason:          fmt.Sprintf("围绕「%s」形式化建立置信度门控判据与泛化误差分析，理论立论扎实，契合高水平学术论文规范。", focus),
				ScoreMeaning:    4.6,
				ScoreInnovation: 4.7,
			},
			{
				Title:           fmt.Sprintf("%s面向「%s」跨场景泛化退化机理与失效边界实证研究", prefix, focus),
				SourceTag:       tagBase + " · 泛化边界",
				Reason:          "系统构造长尾与跨域困难验证子集，定量刻画方法失效边界与理论增益上限。",
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.6,
			},
			{
				Title:           fmt.Sprintf("%s融合结构先验约束的「%s」少样本可解释表征对齐", prefix, focus),
				SourceTag:       tagBase + " · 表征创新",
				Reason:          fmt.Sprintf("在 %s 受限算力与少样本条件下引入领域先验正则项，同步提升表征判别力与可解释性。", gpu),
				ScoreMeaning:    4.6,
				ScoreInnovation: 4.5,
			},
			{
				Title:           fmt.Sprintf("%s基于信息瓶颈视角的「%s」多粒度证据选择机制", prefix, focus),
				SourceTag:       tagBase + " · 信息瓶颈",
				Reason:          fmt.Sprintf("结合 %s 的上下文噪声分析，从信息压缩角度自适应过滤冗余特征。", paperRef),
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.7,
			},
			{
				Title:           fmt.Sprintf("%s针对「%s」扰动鲁棒性的对比正则化与置信区间验证", prefix, focus),
				SourceTag:       tagBase + " · 鲁棒理论",
				Reason:          "通过多随机种子与对抗扰动测试建立完整误差棒与统计检验链条。",
				ScoreMeaning:    4.4,
				ScoreInnovation: 4.5,
			},
		}
	} else {
		tagBase := prof.TagPrefix + " · 工程就业向"
		pool = []candItem{
			{
				Title:           fmt.Sprintf("%s面向「%s」的低延迟轻量化推理与动态裁剪管线", prefix, focus),
				SourceTag:       tagBase + " · " + paperRef,
				Reason:          fmt.Sprintf("紧扣 %s 硬件预算与「%s」线上落地需求，重点压降端到端 P95 响应耗时与显存峰值。", gpu, focus),
				ScoreMeaning:    4.6,
				ScoreInnovation: 4.4,
			},
			{
				Title:           fmt.Sprintf("%s「%s」高可复现自动化评测流水线与吞吐压测基准", prefix, focus),
				SourceTag:       tagBase + " · 评测工程",
				Reason:          fmt.Sprintf("固化数据切片哈希、并发吞吐与延迟剖析脚本，在 %s 上沉淀可直接展示的工程作品集。", gpu),
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.3,
			},
			{
				Title:           fmt.Sprintf("%s基于热点缓存索引与半精度加速的「%s」吞吐优化方案", prefix, focus),
				SourceTag:       tagBase + " · 系统加速",
				Reason:          "针对高频相似请求构建分层缓存与混合精度推理链路，显著降低单位请求算力成本。",
				ScoreMeaning:    4.5,
				ScoreInnovation: 4.4,
			},
			{
				Title:           fmt.Sprintf("%s针对「%s」业务长尾难例的分级路由与兜底重排系统", prefix, focus),
				SourceTag:       tagBase + " · 落地稳健性",
				Reason:          fmt.Sprintf("结合 %s 难例观察设计快慢双通道动态路由，兼顾线上服务 SLA 稳定性与复杂场景准确率。", paperRef),
				ScoreMeaning:    4.6,
				ScoreInnovation: 4.5,
			},
			{
				Title:           fmt.Sprintf("%s面向消费级单卡的「%s」知识蒸馏压缩与部署实践", prefix, focus),
				SourceTag:       tagBase + " · 轻量化部署",
				Reason:          fmt.Sprintf("在 %s 单卡环境完成轻量学生模型蒸馏与量化部署对比，工程闭环清晰。", gpu),
				ScoreMeaning:    4.4,
				ScoreInnovation: 4.3,
			},
			{
				Title:           fmt.Sprintf("%s「%s」端到端服务化接口封装与全链路可观测监控", prefix, focus),
				SourceTag:       tagBase + " · 原型系统",
				Reason:          "构建含耗时分解、坏例回放与指标看板的完整原型系统，突出工程实战能力。",
				ScoreMeaning:    4.4,
				ScoreInnovation: 4.2,
			},
		}
	}

	extCodeRe := regexp.MustCompile(`EXT-\d+`)
	extCodes := extCodeRe.FindAllString(prompt, -1)
	citedRefs := make([]string, 0, 3)
	for _, pc := range uniqPapers {
		if len(citedRefs) < 2 {
			citedRefs = append(citedRefs, pc)
		}
	}
	for _, ec := range extCodes {
		if len(citedRefs) < 3 {
			citedRefs = append(citedRefs, ec)
		}
	}

	pageMatches := anchorPageRe.FindAllString(prompt, -1)
	anchorA := paperRef
	anchorB := paperRef
	if len(pageMatches) >= 1 {
		anchorA = pageMatches[0]
	}
	if len(pageMatches) >= 2 {
		anchorB = pageMatches[1]
	}

	filtered := make([]candItem, 0, len(pool))
	for i := range pool {
		if kwNote != "" && i < 2 {
			pool[i].Reason = pool[i].Reason + kwNote
		}
		gapID := fmt.Sprintf("GAP-0%d", (i%2)+1)
		anc := anchorA
		if i%2 == 1 {
			anc = anchorB
		}
		pool[i].DerivedFromGap = fmt.Sprintf("%s（证据 %s）：弥补多篇对比揭示的受限资源与机制归因空白", gapID, anc)
		pool[i].WhatToResearch = fmt.Sprintf("紧扣选题「%s」与 %s 资源边界，基于 %s 明确研究「%s」的精度-开销权衡边界。", focus, gpu, anc, pool[i].Title)
		pool[i].HowToResearch = fmt.Sprintf("优先对齐文献库 %s 原文数据划分与评价口径，融合关键词复搜文献设计基线对照、单变量消融与显著性检验。", anc)
		pool[i].InnovationPoint = fmt.Sprintf("[%s 创新切口] %s", prof.TagPrefix, pool[i].Reason)
		pool[i].FeasibilityRationale = fmt.Sprintf("基于已就绪公开评测集与 %s 开源基线可在 %s 单卡内直接复现，1~2 天小样本快检即可低成本排除风险，即使极端难例增益受限也可退化为分桶门控保底方案而不会失败。", anc, gpu)
		pool[i].QuickCheckHint = fmt.Sprintf("先抽取 50~100 条难例样本在 %s 上跑通 1~2 天 A/B 快检，验证主指标提升 ≥ 1%% 且耗时受控即启动全量实验。", gpu)
		pool[i].CitedPapers = citedRefs
		// Dynamically adjust scores based on actual GPU, paper count, keyword richness, and candidate index/complexity
		gpuLower := strings.ToLower(gpu)
		gpuDelta := 0.0
		if strings.Contains(gpuLower, "a100") || strings.Contains(gpuLower, "h100") || strings.Contains(gpuLower, "集群") {
			gpuDelta = 0.2
		} else if strings.Contains(gpuLower, "4060") || strings.Contains(gpuLower, "t4") || strings.Contains(gpuLower, "8gb") {
			gpuDelta = -0.3
		}
		kwDelta := 0.0
		if strings.TrimSpace(keywords) != "" {
			kwDelta = 0.1
		}
		paperDelta := float64(minInt(len(uniqPapers), 3)) * 0.05
		pool[i].ScoreMeaning = clampMockScore(pool[i].ScoreMeaning + kwDelta - float64(i)*0.12)
		pool[i].ScoreInnovation = clampMockScore(pool[i].ScoreInnovation + paperDelta - float64(i%3)*0.08)
		pool[i].ScoreFeasibility = clampMockScore(4.35 + gpuDelta - float64(i%3)*0.22)
		if mentorMode == "scoped" {
			trackLabel := "工程就业向"
			if isAcademic {
				trackLabel = "学术深造向"
			}
			pool[i].ScopeBasis = fmt.Sprintf("【%s】拟在导师范围「%s」内开展验证。%s请核对研究对象与方法是否符合约束。", trackLabel, focus, pool[i].Reason)
		}
		if existingSec != "" && strings.Contains(existingSec, pool[i].Title) {
			continue
		}
		filtered = append(filtered, pool[i])
	}
	if len(filtered) == 0 {
		filtered = pool
	}
	if count < len(filtered) {
		filtered = filtered[:count]
	}

	type paperSyn struct {
		RefID             string   `json:"ref_id"`
		CoreMethod        string   `json:"core_method"`
		ResourceCondition string   `json:"resource_condition"`
		KeyLimitation     string   `json:"key_limitation"`
		AnchorCitations   []string `json:"anchor_citations,omitempty"`
	}
	type gapItem struct {
		GapID              string   `json:"gap_id"`
		GapType            string   `json:"gap_type"`
		Title              string   `json:"title"`
		Analysis           string   `json:"analysis"`
		SupportRefs        []string `json:"support_refs"`
		SuggestedDirection string   `json:"suggested_direction"`
	}
	var syns []paperSyn
	for idx, pc := range uniqPapers {
		if idx >= 3 {
			break
		}
		anc := ""
		for _, pm := range pageMatches {
			if strings.Contains(pm, pc) {
				anc = pm
				break
			}
		}
		var ancList []string
		if anc != "" {
			ancList = []string{anc}
		}
		syns = append(syns, paperSyn{
			RefID:         pc,
			CoreMethod:    fmt.Sprintf("围绕「%s」采用特定建模/检索架构与指标优化路线 %s", focus, anc),
			KeyLimitation: fmt.Sprintf("正文实证暴露高资源消耗、单一口径评测或跨分布性能下降问题 %s", anc),
			AnchorCitations: ancList,
		})
	}
	gaps := []gapItem{
		{
			GapID:              "GAP-01",
			GapType:            "算力与资源约束缺口",
			Title:              fmt.Sprintf("现有强基线算力开销过大与 %s 低资源实时约束的矛盾", gpu),
			Analysis:           fmt.Sprintf("横向对比 %s 等正文结论发现，高精度方案多依赖多卡大显存，亟需面向 %s 的轻量化低延迟替代策略。", anchorA, gpu),
			SupportRefs:        nonEmptyStrSlice(anchorA, anchorB),
			SuggestedDirection: filtered[0].Title,
		},
		{
			GapID:              "GAP-02",
			GapType:            "方法机制与消融归因缺口",
			Title:              fmt.Sprintf("「%s」跨场景评测口径不统一与长尾瓶颈归因缺失", focus),
			Analysis:           fmt.Sprintf("综合 %s 与笔记观察，已有工作缺少针对「%s」难例样本的严格单变量控制与统计检验。", anchorB, focus),
			SupportRefs:        nonEmptyStrSlice(anchorB, anchorA),
			SuggestedDirection: filtered[len(filtered)-1].Title,
		},
	}
	envelope := map[string]any{
		"paper_syntheses": syns,
		"research_gaps":   gaps,
		"candidates":      filtered,
	}
	b, _ := json.Marshal(envelope)
	return string(b)
}

func nonEmptyStrSlice(vals ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range vals {
		t := strings.TrimSpace(v)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clampMockScore(v float64) float64 {
	if v > 4.9 {
		v = 4.9
	}
	if v < 3.1 {
		v = 3.1
	}
	return float64(int(v*10+0.5)) / 10
}

func simulateStagesJSON(prof modelProfile, prompt string) string {
	stageCount := parseIntMatch(countRe, prompt, 4, 3, 6)
	totalWeeks := parseIntMatch(totalWeeksRe, prompt, 10, 4, 24)
	extraReq := extractSection(prompt, "【学生个性化规划要求】")
	projName := extractFieldValue(prompt, "课题名称：")
	selected := extractFieldValue(prompt, "当前已选定主线方向：")
	selectedMethod := extractFieldValue(prompt, "当前选定实现方法方案：")
	researchQ := extractFieldValue(prompt, "当前研究问题：")
	mentorDetail := extractFieldValue(prompt, "导师课题/范围说明：")
	keywords := extractFieldValue(prompt, "研究关键词：")
	gpu := extractFieldValue(prompt, "算力设备：")
	if gpu == "" {
		gpu = "当前实验环境"
	}
	degreeReq := extractFieldValue(prompt, "学位/成果要求：")
	if degreeReq == "" {
		degreeReq = "开题报告与可复现实验图表"
	}
	focus := selected
	if focus == "" {
		focus = mentorDetail
	}
	if focus == "" {
		focus = researchQ
	}
	if focus == "" {
		focus = projName
	}
	if focus == "" {
		focus = "课题主线方向"
	}
	coreTopic := extractCoreTopicPhrase(focus)
	if selectedMethod != "" {
		coreTopic = fmt.Sprintf("%s·%s", trimToRunes(coreTopic, 10), trimToRunes(selectedMethod, 14))
	}
	focusShort := trimToRunes(focus, 28)
	if selectedMethod != "" {
		focusShort = fmt.Sprintf("%s（方法：%s）", trimToRunes(focus, 14), trimToRunes(selectedMethod, 18))
	}
	kwNote := ""
	if keywords != "" && !strings.Contains(focusShort, keywords) {
		kwNote = fmt.Sprintf("（结合关键词：%s）", trimToRunes(keywords, 20))
	}
	reqShort := trimToRunes(extraReq, 48)
	if strings.HasPrefix(reqShort, "请结合选定研究方向") {
		reqShort = ""
	}

	type stageItem struct {
		ID              string   `json:"id"`
		StageLabel      string   `json:"stage_label"`
		TaskCode        string   `json:"task_code"`
		Title           string   `json:"title"`
		WeekRange       string   `json:"week_range"`
		Deliverable     string   `json:"deliverable"`
		PlanningBasis   string   `json:"planning_basis,omitempty"`
		QuickValidation string   `json:"quick_validation,omitempty"`
		WorkMilestones  []string `json:"work_milestones,omitempty"`
		DetailedWork    string   `json:"detailed_work,omitempty"`
		Description     string   `json:"description"`
		Status          string   `json:"status"`
	}

	cnNums := []string{"一", "二", "三", "四", "五", "六"}
	out := make([]stageItem, 0, stageCount)
	usedCodes := map[string]bool{}

	// Preserve any [done] tasks from context verbatim.
	for _, m := range doneStageRe.FindAllStringSubmatch(prompt, -1) {
		if len(out) >= stageCount {
			break
		}
		code, title, wr, deliv := strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), strings.TrimSpace(m[3]), strings.TrimSpace(m[4])
		if usedCodes[code] {
			continue
		}
		usedCodes[code] = true
		idx := len(out)
		cleanTitle := strings.TrimSpace(strings.TrimPrefix(title, code))
		if cleanTitle == "" {
			cleanTitle = title
		}
		out = append(out, stageItem{
			ID:          fmt.Sprintf("sd-%d", idx+1),
			StageLabel:  fmt.Sprintf("第%s阶段：%s（%s）", cnNums[idx], cleanTitle, wr),
			TaskCode:    code,
			Title:       title,
			WeekRange:   wr,
			Deliverable: deliv,
			Description: fmt.Sprintf("任务 %s：%s（已完成，原始记录自动锁定）。", code, deliv),
			Status:      "done",
		})
	}

	doneCount := len(out)
	quickFirst := !strings.Contains(prompt, "【未勾选首阶段简单快检")
	type stageBP struct {
		code  string
		title string
		deliv string
		desc  string
	}
	var blueprints []stageBP
	if quickFirst {
		blueprints = []stageBP{
			{
				"E01",
				fmt.Sprintf("「%s」简单可行性快速验证（仅试错验证）", coreTopic),
				fmt.Sprintf("%s可行性快检记录与跑通脚本", trimToRunes(coreTopic, 10)),
				fmt.Sprintf("[%s · 简单可行性快检] 围绕「%s」%s在 %s 上抽取小样本跑通最小验证脚本，仅做低成本可行性试错验证（不代表整个研究）。", prof.TagPrefix, focusShort, kwNote, gpu),
			},
			{
				"E02",
				fmt.Sprintf("「%s」全量基线构建与验证结论完善", coreTopic),
				fmt.Sprintf("%s全量基线与对比完善报告", trimToRunes(coreTopic, 10)),
				fmt.Sprintf("[%s] 在 E01 简单可行性验证通过后正式进入详细研究与全量实验：锁定全量数据集口径，对前期快检原型做完善与补充并在 %s 上复现代表性对比基线。", prof.TagPrefix, gpu),
			},
			{
				"E03",
				fmt.Sprintf("面向「%s」的核心改进深化与单变量消融", coreTopic),
				"单变量消融对照表与显著性检验",
				fmt.Sprintf("[%s] 承接前期验证结论补充完整改进模块，针对「%s」严格控制单一变量开展消融实验并补充统计显著性检验。", prof.TagPrefix, focusShort),
			},
			{
				"E04",
				fmt.Sprintf("「%s」多场景鲁棒验证与开销压测", coreTopic),
				"跨场景泛化报告与效率折中曲线",
				fmt.Sprintf("[%s] 在 %s 条件下测试「%s」跨工况/跨子集泛化稳定性、显存峰值与推理耗时，冻结主实验版本。", prof.TagPrefix, gpu, coreTopic),
			},
			{
				"T05",
				fmt.Sprintf("「%s」阶段成果整合与图表冻结", coreTopic),
				degreeReq,
				fmt.Sprintf("[%s] 汇总前期快速验证与全量实验证据图表，形成%s。", prof.TagPrefix, degreeReq),
			},
			{
				"T06",
				fmt.Sprintf("「%s」研究报告定稿与导师审阅修订", coreTopic),
				"阶段研究报告定稿与答辩材料",
				fmt.Sprintf("[%s] 结合导师反馈补全方法边界与局限性讨论，完成阶段闭环与汇报材料准备。", prof.TagPrefix),
			},
		}
	} else {
		blueprints = []stageBP{
			{
				"E01",
				fmt.Sprintf("「%s」统一评测环境构建与全量基线复现", coreTopic),
				fmt.Sprintf("%s全量基线脚本与初始指标表", trimToRunes(coreTopic, 10)),
				fmt.Sprintf("[%s · %s] 直接进入正式详细研究：围绕「%s」%s锁定全量数据集划分与随机种子，在 %s 上完整复现代表性基线并归档难例错题集。", prof.TagPrefix, prof.AngleSummary, focusShort, kwNote, gpu),
			},
			{
				"E02",
				fmt.Sprintf("「%s」核心改进模块实现与主对比实验", coreTopic),
				fmt.Sprintf("%s核心方法代码与主对比报告", trimToRunes(coreTopic, 10)),
				fmt.Sprintf("[%s] 在 %s 上完整实现「%s」核心改进方案，开展全量主对比实验并拆解延迟与精度增益来源。", prof.TagPrefix, gpu, coreTopic),
			},
			{
				"E03",
				fmt.Sprintf("面向「%s」的细粒度单变量消融与显著性检验", coreTopic),
				"单变量消融对照表与显著性检验",
				fmt.Sprintf("[%s] 针对「%s」逐项剥离改进子模块开展单变量消融实验与多随机种子配对显著性检验。", prof.TagPrefix, focusShort),
			},
			{
				"E04",
				fmt.Sprintf("「%s」多场景鲁棒验证与开销压测", coreTopic),
				"跨场景泛化报告与效率折中曲线",
				fmt.Sprintf("[%s] 在 %s 条件下测试「%s」跨工况/跨子集泛化稳定性、显存峰值与推理耗时，冻结主实验版本。", prof.TagPrefix, gpu, coreTopic),
			},
			{
				"T05",
				fmt.Sprintf("「%s」阶段成果整合与图表冻结", coreTopic),
				degreeReq,
				fmt.Sprintf("[%s] 汇总文献对比矩阵、阶段成果附件与冻结实验数据，形成%s。", prof.TagPrefix, degreeReq),
			},
			{
				"T06",
				fmt.Sprintf("「%s」研究报告定稿与导师审阅修订", coreTopic),
				"阶段研究报告定稿与答辩材料",
				fmt.Sprintf("[%s] 结合导师反馈补全方法边界与局限性讨论，完成阶段闭环与汇报材料准备。", prof.TagPrefix),
			},
		}
	}

	bpIdx := 0
	for len(out) < stageCount && bpIdx < len(blueprints) {
		bp := blueprints[bpIdx]
		bpIdx++
		if usedCodes[bp.code] {
			continue
		}
		idx := len(out)
		startW := idx*totalWeeks/stageCount + 1
		endW := (idx + 1) * totalWeeks / stageCount
		if endW < startW {
			endW = startW
		}
		wr := fmt.Sprintf("第%d—%d周", startW, endW)
		if startW == endW {
			wr = fmt.Sprintf("第%d周", startW)
		}
		desc := bp.desc
		if reqShort != "" && (idx == doneCount || idx == stageCount-2) {
			desc = fmt.Sprintf("%s 结合本次定制要求：%s。", desc, reqShort)
		}
		status := "pending"
		if idx == doneCount {
			status = "in_progress"
		}
		out = append(out, stageItem{
			ID:          fmt.Sprintf("sd-%d", idx+1),
			StageLabel:  fmt.Sprintf("第%s阶段：%s（%s）", cnNums[idx], bp.title, wr),
			TaskCode:    bp.code,
			Title:       bp.code + " " + bp.title,
			WeekRange:   wr,
			Deliverable: bp.deliv,
			PlanningBasis: fmt.Sprintf(
				"紧扣科研规划「%s」第 %d 步核心目标，承接前期结论推进%s。",
				trimToRunes(coreTopic, 20), idx+1, bp.title,
			),
			QuickValidation: fmt.Sprintf(
				"【%s · 1~2天可行性快检】先抽取 50~100 条小样本或简化工况在 %s 上跑通最小闭环脚本，确认核心指标方向正向且无显存/超时异常后再启动全量实验。",
				prof.TagPrefix, gpu,
			),
			WorkMilestones: []string{
				fmt.Sprintf("%s 前半：结合文献库基线统一「%s」小样本快检脚本与控制变量配置", wr, trimToRunes(coreTopic, 16)),
				fmt.Sprintf("%s 中段：完成可行性快检阈值核对，在 %s 上执行主对照实验并记录过程日志", wr, gpu),
				fmt.Sprintf("%s 后半：汇总定量指标与误差剖析，归档阶段成果《%s》", wr, bp.deliv),
			},
			DetailedWork: desc,
			Description:  desc,
			Status:       status,
		})
	}

	b, _ := json.Marshal(out)
	return string(b)
}

func simulateFixedTopicAnalysisJSON(prof modelProfile, prompt string) string {
	specified := extractSection(prompt, "【老师指定的课题与要求】")
	if specified == "" {
		specified = extractFieldValue(prompt, "课题名称：")
	}
	gpu := extractFieldValue(prompt, "算力设备：")
	if gpu == "" {
		gpu = "当前实验显卡"
	}
	keywords := extractFieldValue(prompt, "研究关键词：")
	papers := paperCodeRe.FindAllString(prompt, -1)
	paperRef := "课题内参考文献"
	if len(papers) >= 2 {
		paperRef = papers[0] + "、" + papers[1]
	} else if len(papers) == 1 {
		paperRef = papers[0]
	}
	shortTopic := trimToRunes(specified, 36)
	kwHint := ""
	if keywords != "" {
		kwHint = fmt.Sprintf("（聚焦关键词：%s）", trimToRunes(keywords, 28))
	}

	out := map[string]any{
		"specified_topic":  specified,
		"refined_question": fmt.Sprintf("在 %s 约束下，围绕导师指定课题「%s」%s，如何通过轻量化模块改进与单变量控制在核心准确率与推理延迟间取得显著增益？", gpu, shortTopic, kwHint),
		"what_to_research": fmt.Sprintf("紧扣导师指定课题「%s」%s，研究在 %s 受限硬件下兼顾主任务精度与低计算延迟的可验证方法边界。", shortTopic, kwHint, gpu),
		"how_to_research":  fmt.Sprintf("优先对齐课题文献库 %s 的数据划分与评价口径，融合关键词检索复搜文献的方法切口，按「小样本快检—核心改进—单变量消融—显著性检验」推进。", paperRef),
		"innovation_points": []string{
			fmt.Sprintf("针对 %s 暴露的计算开销与复杂样本退化问题，设计适配 %s 的轻量化自适应改进模块；", paperRef, gpu),
			fmt.Sprintf("建立围绕「%s」的严格单变量消融与多随机种子统计显著性验证体系。", shortTopic),
		},
		"academic_significance":  fmt.Sprintf("[%s 分析] 老师指定的课题切入领域核心矛盾：通过统一实验评价口径并拆解各技术因子独立贡献，能够弥补 %s 中多变量耦合、缺乏长尾难例归因的学术空白。", prof.TagPrefix, paperRef),
		"practical_significance": fmt.Sprintf("紧扣 %s 实际硬件边界，避免依赖昂贵算力集群，所形成的轻量化管线与基准脚本可直接服务实际系统部署与后续师弟师妹复现。", gpu),
		"literature_connection":  fmt.Sprintf("充分吸收 %s 的方法框架与研究笔记中的失误观察，将原文献在高延迟或小样本边缘退化上的局限直接转化为本课题的核心改进切口。", paperRef),
		"implementation_steps": []map[string]string{
			{
				"step_title":   "第一步：数据口径锁定与基线复现",
				"method":       fmt.Sprintf("[%s] 固定随机种子与预处理规则，在 %s 上完整复现 %s 代表性基线并导出难例错题集。", prof.TagPrefix, gpu, paperRef),
				"dataset_plan": "采用当前课题已就绪的公开标准评测集，划分训练/验证/难例测试子集。",
				"metrics":      "核心召回率/准确率、单次响应延迟（ms）、显存峰值（GB）",
			},
			{
				"step_title":   "第二步：核心方法模块实现与调优",
				"method":       fmt.Sprintf("[%s] 针对「%s」实现核心改进机制%s，结合半精度推理与动态裁剪控制计算开销。", prof.TagPrefix, shortTopic, kwHint),
				"dataset_plan": "在验证集进行关键超参数敏感度扫描，锁定主实验版本。",
				"metrics":      "相对基线净增益、难例子集提升幅度、吞吐效率",
			},
			{
				"step_title":   "第三步：单变量消融与显著性验证",
				"method":       fmt.Sprintf("[%s] 逐项剥离改进模块开展严格单变量消融实验，并完成配对统计显著性检验与图表归档。", prof.TagPrefix),
				"dataset_plan": "全量标准测试集 + 跨分布鲁棒性验证集。",
				"metrics":      "消融贡献分解表、p-value 显著性指标、精度-延迟折中曲线",
			},
		},
		"key_challenges_and_fixes": fmt.Sprintf("主要挑战在于 %s 单卡显存限制与复杂样本泛化波动；建议采用梯度累积、特征缓存与分阶段冻结调优策略稳步落地。", gpu),
		"feasibility_rationale":    fmt.Sprintf("公开基准与 %s 基线代码可直接复现，%s 单卡算力与半精度推理留有充足显存余量，首轮小样本快检即可在低成本下锁定正向收益，具备稳妥退化保底路径而不会失败。", paperRef, gpu),
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func simulateStageReportJSON(prof modelProfile, prompt string) string {
	projName := extractFieldValue(prompt, "课题名称：")
	researchQ := extractFieldValue(prompt, "核心研究问题：")
	selected := extractFieldValue(prompt, "已选定主线方向：")
	mentorInfo := extractFieldValue(prompt, "导师模式与范围：")
	keywords := extractFieldValue(prompt, "研究关键词：")
	gpu := extractFieldValue(prompt, "算力与数据集条件：")
	methodNote := extractSection(prompt, "【研究方式与技术路线说明】")
	stagesSec := extractSection(prompt, "【阶段完成进度与已提交成果文件】")
	resultsNote := extractSection(prompt, "【学生补充结果与结论说明】")

	topic := selected
	if topic == "" {
		topic = researchQ
	}
	if topic == "" {
		topic = projName
	}
	if topic == "" {
		topic = "当前研究主线"
	}
	coreTopic := extractCoreTopicPhrase(topic)

	paperMarkers := paperMarkerRe.FindAllString(prompt, -1)
	expMarkers := expMarkerRe.FindAllString(prompt, -1)
	paperRef1 := ""
	paperRef2 := ""
	if len(paperMarkers) >= 1 {
		paperRef1 = " " + paperMarkers[0]
	}
	if len(paperMarkers) >= 2 && paperMarkers[1] != paperMarkers[0] {
		paperRef2 = " 与 " + paperMarkers[1]
	}
	expRef1 := ""
	expRef2 := ""
	if len(expMarkers) >= 1 {
		expRef1 = " " + expMarkers[0]
	}
	if len(expMarkers) >= 2 && expMarkers[1] != expMarkers[0] {
		expRef2 = " 及对照版本 " + expMarkers[1]
	}

	var delivLines []string
	var stageLines []string
	for _, line := range strings.Split(stagesSec, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "成果文件《") {
			delivLines = append(delivLines, strings.TrimPrefix(trimmed, "- "))
		} else if strings.HasPrefix(trimmed, "-") {
			stageLines = append(stageLines, strings.TrimPrefix(trimmed, "- "))
		}
	}

	methodSummary := fmt.Sprintf("采用「基线对齐—瓶颈归因—单变量消融—效率验证」的递进式实证研究方法（%s 分析视角：%s）", prof.TagPrefix, prof.AngleSummary)
	if methodNote != "" && methodNote != "未额外补充" {
		methodSummary = fmt.Sprintf("%s；结合本阶段具体研究方式：%s", methodSummary, trimToRunes(methodNote, 180))
	}
	kwLine := ""
	if keywords != "" {
		kwLine = fmt.Sprintf("围绕核心技术要素「%s」，", trimToRunes(keywords, 36))
	}
	if gpu == "" {
		gpu = "课题既定硬件与标准评测集"
	}

	backgroundMd := fmt.Sprintf(
		"### 1. 选题背景与问题定义\n本阶段围绕「%s」展开研究（导师范围与课题约束：%s）。针对前期文献调研揭示的精度与计算开销权衡矛盾%s%s，重点回答核心科学/工程问题：**%s**。\n\n### 2. 研究方式与技术路线\n%s%s。实验环境与数据口径严格固定在 %s 条件下，确保随机种子、评估切片与评价指标全程可复现。",
		trimToRunes(topic, 42),
		trimToRunes(mentorInfo, 48),
		paperRef1,
		paperRef2,
		trimToRunes(topic, 56),
		kwLine,
		methodSummary,
		trimToRunes(gpu, 54),
	)

	var resultsBuilder strings.Builder
	resultsBuilder.WriteString("### 1. 阶段计划执行进展\n")
	if len(stageLines) > 0 {
		limit := len(stageLines)
		if limit > 4 {
			limit = 4
		}
		for i := 0; i < limit; i++ {
			fmt.Fprintf(&resultsBuilder, "- %s\n", stageLines[i])
		}
	} else {
		fmt.Fprintf(&resultsBuilder, "- 已围绕「%s」推进基线标定与对照方案验证。\n", coreTopic)
	}

	resultsBuilder.WriteString("\n### 2. 已提交阶段成果文件与核心结果汇总\n")
	if len(delivLines) > 0 {
		for _, dl := range delivLines {
			fmt.Fprintf(&resultsBuilder, "- %s\n", dl)
		}
	} else {
		resultsBuilder.WriteString("- 当前阶段已整理实验参数与阶段记录（可在进度排期页继续附加原始成果文件供导师查阅）。\n")
	}
	if expRef1 != "" {
		fmt.Fprintf(&resultsBuilder, "\n结合归档实验数据%s%s可见，改进策略在保持端到端计算开销可控的前提下取得了稳定正向增益，验证了单变量设计的独立贡献。", expRef1, expRef2)
	} else {
		fmt.Fprintf(&resultsBuilder, "\n基于 [%s] 模型对当前阶段记录与研究方式的综合归纳，核心基线与验证链路已跑通，关键观测指标符合阶段预期。", prof.TagPrefix)
	}
	if resultsNote != "" && resultsNote != "未额外补充" {
		fmt.Fprintf(&resultsBuilder, "\n\n**阶段核心实验/成果结论补充**：%s", trimToRunes(resultsNote, 240))
	}

	nextPlanMd := fmt.Sprintf(
		"1. **深化单变量消融与统计检验**：针对「%s」进一步剥离耦合超参数，补充多随机种子误差棒与配对显著性检验（p-value）；\n2. **长尾难例与跨场景鲁棒性验证**：结合前期错例归因扩展边界测试子集，绘制精度-延迟帕累托折中曲线；\n3. **完善阶段成果归档与导师审阅闭环**：同步最新实验脚本与图表附件，按导师反馈意见迭代下一阶段排期与开题/论文正文。",
		coreTopic,
	)

	out := map[string]string{
		"title":         fmt.Sprintf("《%s》阶段研究进展与成果分析报告（%s 生成）", coreTopic, prof.TagPrefix),
		"background_md": backgroundMd,
		"results_md":    resultsBuilder.String(),
		"next_plan_md":  nextPlanMd,
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func simulateGeneralReply(prof modelProfile, prompt string) string {
	summary := trimToRunes(prompt, 60)
	return fmt.Sprintf(
		"【模拟模型 %s 响应】已收到你的研究输入（%s）。按 %s 视角建议：\n1. 先明确单一可验证的核心研究问题与固定评测数据集版本；\n2. 在当前算力约束下建立可复现基线，拆分单变量对照实验；\n3. 补充统计显著性检验与耗时对比图表，形成阶段可验收交付物。\n（提示：当前经由本地模拟 AI 模型接口返回；配置外部 API Key 后将无缝切换真实大模型。）",
		prof.ID, summary, prof.AngleSummary,
	)
}

// SimulateChatCompletion generates an OpenAI-compatible simulated completion for any selectable model.
func SimulateChatCompletion(req MockChatRequest) MockChatResponse {
	prof := findModelProfile(req.Model)
	var userText strings.Builder
	for _, m := range req.Messages {
		if m.Role == "user" {
			if userText.Len() > 0 {
				userText.WriteString("\n")
			}
			userText.WriteString(m.Content)
		}
	}
	prompt := strings.TrimSpace(userText.String())
	if prompt == "" && len(req.Messages) > 0 {
		prompt = req.Messages[len(req.Messages)-1].Content
	}

	var content string
	switch {
	case strings.Contains(prompt, "自动生成结构化阶段研究报告") && strings.Contains(prompt, "background_md"):
		content = simulateStageReportJSON(prof, prompt)
	case strings.Contains(prompt, "既定课题实现方法与研究意义") && strings.Contains(prompt, "implementation_steps"):
		content = simulateFixedTopicAnalysisJSON(prof, prompt)
	case strings.Contains(prompt, "课题方案") && strings.Contains(prompt, "initial_candidates"):
		content = simulateProjectIdeationJSON(prof, prompt)
	case (strings.Contains(prompt, "高质量候选研究方向") || strings.Contains(prompt, "候选研究课题") || strings.Contains(prompt, "最佳方法方案") || strings.Contains(prompt, `"candidates"`)) && strings.Contains(prompt, "score_innovation"):
		content = simulateCandidatesJSON(prof, prompt)
	case strings.Contains(prompt, "循序渐进的阶段研究计划") && strings.Contains(prompt, "stage_label"):
		content = simulateStagesJSON(prof, prompt)
	case strings.Contains(prompt, "score_meaning") && strings.Contains(prompt, "score_innovation"):
		content = fmt.Sprintf(`{"score_meaning":4.5,"score_innovation":4.4,"reason":"[%s 评估] 切入点清晰且适配当前课题算力条件，建议纳入三维比选。"}`, prof.TagPrefix)
	default:
		content = simulateGeneralReply(prof, prompt)
	}

	promptTokens := len([]rune(prompt))/2 + 24
	completionTokens := len([]rune(content))/2 + 16

	resp := MockChatResponse{
		ID:        fmt.Sprintf("chatcmpl-sim-%d", time.Now().UnixNano()),
		Object:    "chat.completion",
		Created:   time.Now().Unix(),
		Model:     prof.ID,
		Simulated: true,
	}
	resp.Choices = []struct {
		Index        int         `json:"index"`
		Message      ChatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	}{
		{
			Index:        0,
			Message:      ChatMessage{Role: "assistant", Content: content},
			FinishReason: "stop",
		},
	}
	resp.Usage.PromptTokens = promptTokens
	resp.Usage.CompletionTokens = completionTokens
	resp.Usage.TotalTokens = promptTokens + completionTokens
	return resp
}

// StreamSimulatedChat streams a simulated completion in chunks matching OpenAI SSE semantics.
func StreamSimulatedChat(ctx context.Context, modelID, systemPrompt, prompt string, delta func(string) error) (*service.Usage, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	resp := SimulateChatCompletion(MockChatRequest{
		Model: modelID,
		Messages: []ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: prompt},
		},
		Stream: true,
	})
	content := ""
	if len(resp.Choices) > 0 {
		content = resp.Choices[0].Message.Content
	}
	runes := []rune(content)
	step := 48
	for i := 0; i < len(runes); i += step {
		if err := ctx.Err(); err != nil {
			return nil, resp.Model, err
		}
		end := i + step
		if end > len(runes) {
			end = len(runes)
		}
		if err := delta(string(runes[i:end])); err != nil {
			return nil, resp.Model, err
		}
	}
	return &service.Usage{
		In:  resp.Usage.PromptTokens,
		Out: resp.Usage.CompletionTokens,
	}, resp.Model, nil
}
