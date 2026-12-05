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
	Scores      map[string]int
	Ambiguous   bool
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
		{"code", 4}, {"script", 4}, {"traceback", 4},
		{"代码", 4}, {"脚本", 4}, {"python", 4}, {"matplotlib", 4}, {"seaborn", 4},
		{"统计检验", 4}, {"显著性检验", 4}, {"t检验", 4}, {"p值", 3}, {"卡方", 3}, {"wilcoxon", 4},
		{"绘图", 3}, {"画图", 3}, {"debug", 4}, {"报错", 3}, {"sql", 3}, {"bash", 3},
		{"正则", 3}, {"数据清洗", 3}, {"绘图脚本", 5},
	},
	TierReasoning: {
		{"causal", 4}, {"feasibility", 4}, {"hypothesis", 3},
		{"归因", 4}, {"推理", 4}, {"为什么", 3}, {"原因", 3}, {"异常", 3}, {"掉点", 4}, {"下降", 2},
		{"选题评估", 5}, {"可行性", 4}, {"实验设计", 4}, {"消融", 4}, {"单变量", 4}, {"对照方案", 4},
		{"多跳", 4}, {"权衡", 3}, {"瓶颈", 3}, {"如何优化", 3}, {"怎么改进", 3}, {"延迟控制", 3},
		{"how", 1}, {"why", 3},
	},
	TierLongContext: {
		{"summarize", 4}, {"compare", 3}, {"extract", 3}, {"review", 3},
		{"周报", 3}, {"月报", 3},
		{"对比", 3}, {"比较", 3}, {"综述", 4}, {"全文", 4}, {"多篇", 4}, {"要点", 4},
		{"阶段报告", 5}, {"汇报要点", 4}, {"总结全文", 4}, {"章节", 3}, {"实验条件", 3},
		{"局限性", 3}, {"控制变量", 3}, {"报告草稿", 4},
	},
	TierLight: {
		{"classify", 3}, {"rewrite", 3}, {"translate", 3}, {"keywords", 3},
		{"分类", 3}, {"标签", 3}, {"打标", 3}, {"改写", 3}, {"检索词", 4}, {"扩写", 3},
		{"翻译", 3}, {"润色", 3}, {"关键词", 3}, {"格式化", 3}, {"标题", 2},
	},
}

// English features match whole words: e.g. "show" must not trigger "how".
func hasFeature(text, feature string) bool {
	for _, b := range []byte(feature) {
		if b >= 128 {
			return strings.Contains(text, feature)
		}
	}
	wordByte := func(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' }
	for offset := 0; offset < len(text); {
		i := strings.Index(text[offset:], feature)
		if i < 0 {
			return false
		}
		i += offset
		end := i + len(feature)
		if (i == 0 || !wordByte(text[i-1])) && (end == len(text) || !wordByte(text[end])) {
			return true
		}
		offset = i + 1
	}
	return false
}

func codeRequested(text string) bool {
	artifact := false
	for _, word := range []string{"代码", "脚本", "python", "sql", "code", "script"} {
		artifact = artifact || hasFeature(text, word)
	}
	if !artifact {
		return false
	}
	for _, word := range []string{"生成", "编写", "修复", "调试", "帮我写", "写一个", "write", "generate", "fix", "debug"} {
		if hasFeature(text, word) {
			return true
		}
	}
	return false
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
					Scores:      map[string]int{rule.tier: 100},
				}
			}
		}
	}
	// Explicit exclusions describe the requested output, rather than code to generate.
	for _, phrase := range []string{"不要生成代码", "不需要代码", "不写代码", "不用写代码", "不要代码"} {
		lower = strings.ReplaceAll(lower, phrase, "")
	}

	scores := map[string]int{}
	hits := map[string][]string{}
	for tier, features := range tierFeatures {
		for _, f := range features {
			if hasFeature(lower, f.word) {
				scores[tier] += f.weight
				hits[tier] = append(hits[tier], f.word)
			}
		}
	}
	if codeRequested(lower) {
		return Classification{Tier: TierCode, Score: scores[TierCode], MatchedBy: "intent", MatchedHits: hits[TierCode], Scores: scores}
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
			Scores:    scores,
			Ambiguous: true,
		}
	}
	second := 0
	for tier, score := range scores {
		if tier != bestTier && score > second {
			second = score
		}
	}
	return Classification{
		Tier:        bestTier,
		Score:       bestScore,
		MatchedBy:   "features",
		MatchedHits: hits[bestTier],
		Scores:      scores,
		Ambiguous:   second > 0 && bestScore-second <= 2,
	}
}

// FormatReason returns a concise human-readable classification summary.
func (c Classification) FormatReason() string {
	if len(c.MatchedHits) == 0 {
		return fmt.Sprintf("默认轻量通道（%s）", c.Tier)
	}
	return fmt.Sprintf("命中 %s 通道（%s: %s）", c.Tier, c.MatchedBy, strings.Join(c.MatchedHits, "、"))
}
