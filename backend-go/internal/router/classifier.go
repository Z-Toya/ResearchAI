package router

import (
	"fmt"
	"strings"
)

const (
	TierLight       = "light"
	TierLongContext = "long_context"
	TierReasoning   = "reasoning"
	TierCode        = "code"
)

// Classification describes why a query was routed to a model tier.
type Classification struct {
	Tier        string
	Score       int
	MatchedBy   string
	MatchedHits []string
}

type prefixRule struct {
	tier     string
	prefixes []string
}

type keywordWeight struct {
	word   string
	weight int
}

var explicitPrefixes = []prefixRule{
	{tier: TierCode, prefixes: []string{"[code]", "代码:", "代码：", "脚本:", "脚本：", "统计检验:", "统计检验："}},
	{tier: TierReasoning, prefixes: []string{"[reasoning]", "归因:", "归因：", "评估:", "评估：", "推理:", "推理："}},
	{tier: TierLongContext, prefixes: []string{"[long]", "[long_context]", "要点:", "要点：", "对比:", "对比：", "报告:", "报告：", "综述:", "综述："}},
	{tier: TierLight, prefixes: []string{"[light]", "分类:", "分类：", "标签:", "标签：", "改写:", "改写："}},
}

var tierFeatures = map[string][]keywordWeight{
	TierCode: {
		{"代码", 4}, {"脚本", 4}, {"python", 4}, {"matplotlib", 4}, {"seaborn", 4},
		{"统计检验", 4}, {"显著性检验", 4}, {"t检验", 4}, {"p值", 3}, {"卡方", 3}, {"wilcoxon", 4},
		{"绘图", 3}, {"画图", 3}, {"debug", 4}, {"报错", 3}, {"sql", 3}, {"bash", 3},
		{"正则", 3}, {"数据清洗", 3}, {"绘图脚本", 5},
	},
	TierReasoning: {
		{"归因", 4}, {"推理", 4}, {"为什么", 3}, {"原因", 3}, {"异常", 3}, {"掉点", 4}, {"下降", 2},
		{"选题评估", 5}, {"可行性", 4}, {"实验设计", 4}, {"消融", 4}, {"单变量", 4}, {"对照方案", 4},
		{"多跳", 4}, {"权衡", 3}, {"瓶颈", 3}, {"如何优化", 3}, {"怎么改进", 3}, {"延迟控制", 3},
		{"how", 1}, {"why", 3},
	},
	TierLongContext: {
		{"对比", 3}, {"比较", 3}, {"综述", 4}, {"全文", 4}, {"多篇", 4}, {"要点", 4},
		{"阶段报告", 5}, {"汇报要点", 4}, {"总结全文", 4}, {"章节", 3}, {"实验条件", 3},
		{"局限性", 3}, {"控制变量", 3}, {"报告草稿", 4},
	},
	TierLight: {
		{"分类", 3}, {"标签", 3}, {"打标", 3}, {"改写", 3}, {"检索词", 4}, {"扩写", 3},
		{"翻译", 3}, {"润色", 3}, {"关键词", 3}, {"格式化", 3}, {"标题", 2},
	},
}

// tierPriority resolves ties deterministically: code > reasoning > long_context > light.
var tierPriority = []string{TierCode, TierReasoning, TierLongContext, TierLight}

// Classify returns the selected model tier for query.
func Classify(query string) string {
	return ClassifyDetailed(query).Tier
}

// ClassifyDetailed evaluates rule prefixes and weighted keyword features to choose a tier.
func ClassifyDetailed(query string) Classification {
	trimmed := strings.TrimSpace(query)
	lower := strings.ToLower(trimmed)

	for _, rule := range explicitPrefixes {
		for _, p := range rule.prefixes {
			if strings.HasPrefix(lower, strings.ToLower(p)) {
				return Classification{
					Tier:        rule.tier,
					Score:       100,
					MatchedBy:   "prefix",
					MatchedHits: []string{p},
				}
			}
		}
	}

	scores := map[string]int{}
	hits := map[string][]string{}
	for tier, features := range tierFeatures {
		for _, f := range features {
			if strings.Contains(lower, f.word) {
				scores[tier] += f.weight
				hits[tier] = append(hits[tier], f.word)
			}
		}
	}

	if len([]rune(lower)) > 500 {
		scores[TierLongContext] += 4
		hits[TierLongContext] = append(hits[TierLongContext], "length>500")
	}

	bestTier := TierLight
	bestScore := 0
	for _, tier := range tierPriority {
		if scores[tier] > bestScore {
			bestScore = scores[tier]
			bestTier = tier
		}
	}
	if bestScore == 0 {
		return Classification{
			Tier:      TierLight,
			Score:     0,
			MatchedBy: "default",
		}
	}
	return Classification{
		Tier:        bestTier,
		Score:       bestScore,
		MatchedBy:   "features",
		MatchedHits: hits[bestTier],
	}
}

// FormatReason returns a concise human-readable classification summary.
func (c Classification) FormatReason() string {
	if len(c.MatchedHits) == 0 {
		return fmt.Sprintf("默认轻量通道（%s）", c.Tier)
	}
	return fmt.Sprintf("命中 %s 通道（%s: %s）", c.Tier, c.MatchedBy, strings.Join(c.MatchedHits, "、"))
}
