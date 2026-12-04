package service

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ProjectProfile aggregates multi-signal academic context for cold-start-friendly content recommendation.
type ProjectProfile struct {
	ProjectID        string
	Name             string
	Field            string
	ResearchQuestion string
	GPUSpec          string
	CareerGoal       string
	PaperTitles      []string
	PaperLimitations []string
	ActiveTaskCodes  []string
	ActiveTaskTexts  []string
	ExperimentAlerts []string
	AdoptedTitles    []string
	ExpandedTerms    []string
}

// RankedRecommendation captures a selected recommendation and its explainable score breakdown.
type RankedRecommendation struct {
	Fixture          RecommendationFixture
	FinalScore       float64
	RelScore         float64
	FreshScore       float64
	TaskScore        float64
	GapScore         float64
	TransferScore    float64
	DupPenalty       float64
	MMRScore         float64
	IsCrossDomain    bool
	SharedTechniques []string
	MatchedTerms     []string
	MatchedTask      string
	ExplainReason    string
}

const (
	bm25K1           = 1.5
	bm25B            = 0.75
	rrfK             = 60.0
	mmrLambda        = 0.72
	weightRel        = 0.45
	weightFresh      = 0.15
	weightTask       = 0.20
	weightGap        = 0.20
	dupPenaltyWeight = 0.85
)

var englishStopwords = map[string]bool{
	"the": true, "for": true, "and": true, "of": true, "in": true, "to": true,
	"with": true, "on": true, "by": true, "is": true, "are": true, "an": true,
	"as": true, "at": true, "from": true, "that": true, "this": true, "via": true,
	"how": true, "into": true, "using": true, "based": true, "all": true, "once": true,
	"through": true, "towards": true, "call": true, "study": true, "research": true,
}

var chineseStopBigrams = map[string]bool{
	"研究": true, "方法": true, "分析": true, "基于": true, "用于": true, "以及": true,
	"通过": true, "进行": true, "实现": true, "提供": true, "结果": true, "使用": true,
	"相关": true, "主要": true, "针对": true, "结合": true, "当前": true, "课题": true,
	"实验": true, "模型": true, "问题": true, "论文": true, "数据": true,
}

// tokenize splits mixed Chinese/English academic text into lowercased ASCII words and overlapping Han bi-grams.
// Pure Go with zero external dictionary dependencies, running in microseconds on CPU.
func tokenize(text string) []string {
	lower := strings.ToLower(text)
	runes := []rune(lower)
	out := make([]string, 0, len(runes)/2+4)

	for i := 0; i < len(runes); {
		r := runes[i]
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			j := i
			for j < len(runes) && ((runes[j] >= 'a' && runes[j] <= 'z') || (runes[j] >= '0' && runes[j] <= '9')) {
				j++
			}
			word := string(runes[i:j])
			if len(word) >= 2 && !englishStopwords[word] {
				out = append(out, word)
			}
			i = j
			continue
		}
		if unicode.Is(unicode.Han, r) {
			j := i
			for j < len(runes) && unicode.Is(unicode.Han, runes[j]) {
				j++
			}
			seg := runes[i:j]
			if len(seg) == 1 {
				out = append(out, string(seg))
			} else {
				for k := 0; k < len(seg)-1; k++ {
					bg := string(seg[k : k+2])
					if !chineseStopBigrams[bg] {
						out = append(out, bg)
					}
				}
			}
			i = j
			continue
		}
		i++
	}
	return out
}

func termFreq(tokens []string) map[string]int {
	tf := make(map[string]int, len(tokens))
	for _, t := range tokens {
		tf[t]++
	}
	return tf
}

func tfidfVector(tf map[string]int, idf map[string]float64) (map[string]float64, float64) {
	vec := make(map[string]float64, len(tf))
	normSq := 0.0
	for term, count := range tf {
		if count <= 0 {
			continue
		}
		w := (1.0 + math.Log(float64(count))) * idf[term]
		if w == 0 {
			continue
		}
		vec[term] = w
		normSq += w * w
	}
	return vec, math.Sqrt(normSq)
}

func cosineSim(a map[string]float64, normA float64, b map[string]float64, normB float64) float64 {
	if normA == 0 || normB == 0 {
		return 0
	}
	// Iterate over smaller map for speed.
	if len(a) > len(b) {
		a, b = b, a
	}
	dot := 0.0
	for term, va := range a {
		if vb, ok := b[term]; ok {
			dot += va * vb
		}
	}
	return dot / (normA * normB)
}

func fixtureFullText(f RecommendationFixture) string {
	return strings.Join([]string{
		f.Title,
		f.SourceVenue,
		f.DomainLabel,
		strings.Join(f.Domains, " "),
		strings.Join(f.Techniques, " "),
		strings.Join(f.Tags, " "),
		f.Summary,
		f.SolvesGaps,
		f.DefaultReason,
	}, " ")
}

func fixtureGapText(f RecommendationFixture) string {
	return strings.Join([]string{
		f.SolvesGaps,
		strings.Join(f.Tags, " "),
		f.Summary,
		f.DefaultReason,
	}, " ")
}

func isGeneralFixture(f RecommendationFixture) bool {
	for _, d := range f.Domains {
		ld := strings.ToLower(strings.TrimSpace(d))
		if ld == "通用" || ld == "general" {
			return true
		}
	}
	return false
}

// freshnessScore applies exponential time decay exp(-lambda * ageYears) by rec_type.
// Frontier papers decay fastest; classic skill methodologies decay slowly.
func freshnessScore(pubDate, recType string, now time.Time) float64 {
	year, month := parseYearMonth(pubDate)
	if year == 0 {
		return 0.7
	}
	pub := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	ageYears := now.Sub(pub).Hours() / (24.0 * 365.25)
	if ageYears < 0 {
		ageYears = 0
	}
	lambda := 0.20
	switch recType {
	case "frontier":
		lambda = 0.35
	case "similar":
		lambda = 0.20
	case "skill":
		lambda = 0.05
	}
	return math.Exp(-lambda * ageYears)
}

func parseYearMonth(pubDate string) (int, int) {
	s := strings.TrimSpace(pubDate)
	if len(s) < 4 {
		return 0, 1
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1990 || y > 2100 {
		return 0, 1
	}
	m := 6
	if len(s) >= 7 && (s[4] == '-' || s[4] == '/') {
		if parsedM, err := strconv.Atoi(s[5:7]); err == nil && parsedM >= 1 && parsedM <= 12 {
			m = parsedM
		}
	}
	return y, m
}

func recExtractPaperAlias(lowerTitle string) string {
	if idx := strings.Index(lowerTitle, ":"); idx > 0 {
		prefix := strings.TrimSpace(lowerTitle[:idx])
		if len(prefix) >= 5 && len(prefix) <= 24 && !strings.Contains(prefix, " ") {
			return prefix
		}
	}
	if start := strings.LastIndex(lowerTitle, "("); start >= 0 {
		if end := strings.Index(lowerTitle[start:], ")"); end > 1 {
			alias := strings.TrimSpace(lowerTitle[start+1 : start+end])
			if len(alias) >= 5 && len(alias) <= 24 && !strings.Contains(alias, " ") {
				return alias
			}
		}
	}
	return ""
}

func titleDuplicatePenalty(candidateTitle string, existingTitles []string) float64 {
	candNorm := strings.ToLower(strings.TrimSpace(candidateTitle))
	if candNorm == "" || len(existingTitles) == 0 {
		return 0
	}
	candAlias := recExtractPaperAlias(candNorm)
	candTokens := termFreq(tokenize(candNorm))
	for _, ex := range existingTitles {
		exNorm := strings.ToLower(strings.TrimSpace(ex))
		if exNorm == "" {
			continue
		}
		if candNorm == exNorm {
			return dupPenaltyWeight
		}
		if candAlias != "" && candAlias == recExtractPaperAlias(exNorm) {
			return dupPenaltyWeight
		}
		if len([]rune(exNorm)) >= 12 && (strings.Contains(candNorm, exNorm) || strings.Contains(exNorm, candNorm)) {
			return dupPenaltyWeight
		}
		exTokens := termFreq(tokenize(exNorm))
		if len(candTokens) > 0 && len(exTokens) > 0 {
			inter := 0
			for t := range candTokens {
				if exTokens[t] > 0 {
					inter++
				}
			}
			union := len(candTokens) + len(exTokens) - inter
			if union > 0 && float64(inter)/float64(union) >= 0.65 {
				return dupPenaltyWeight
			}
		}
	}
	return 0
}

// RankRecommendations executes a 3-stage pure-Go hybrid academic recommendation pipeline:
//
//	Stage 1: Okapi BM25 + TF-IDF Cosine dual-channel recall fused with RRF (k=60)
//	Stage 2: Multi-factor academic reranking (Relevance + Exponential Time Decay + Active Task/Alert Boost + Limitation Gap Boost - Duplicate Penalty)
//	Stage 3: Maximal Marginal Relevance (MMR, lambda=0.72) diversity reranking across content & rec_type
func RankRecommendations(profile ProjectProfile, fixtures []RecommendationFixture, topK int, now time.Time) []RankedRecommendation {
	n := len(fixtures)
	if n == 0 || topK <= 0 {
		return nil
	}
	if topK > n {
		topK = n
	}

	// Build candidate token lists, term frequencies, doc lengths, and corpus DF.
	docTokens := make([][]string, n)
	docTFs := make([]map[string]int, n)
	gapTFs := make([]map[string]int, n)
	df := make(map[string]int, 256)
	totalLen := 0

	for i, f := range fixtures {
		toks := tokenize(fixtureFullText(f))
		docTokens[i] = toks
		tf := termFreq(toks)
		docTFs[i] = tf
		gapTFs[i] = termFreq(tokenize(fixtureGapText(f)))
		totalLen += len(toks)
		for term := range tf {
			df[term]++
		}
	}
	avgDL := float64(totalLen) / float64(n)
	if avgDL == 0 {
		avgDL = 1
	}

	// Precompute smooth TF-IDF IDF and BM25 IDF tables.
	tfidfIDF := make(map[string]float64, len(df))
	bm25IDF := make(map[string]float64, len(df))
	nf := float64(n)
	for term, freq := range df {
		ff := float64(freq)
		tfidfIDF[term] = math.Log((nf+1.0)/(ff+1.0)) + 1.0
		bm25IDF[term] = math.Log(1.0 + (nf-ff+0.5)/(ff+0.5))
	}

	// Precompute candidate TF-IDF vectors for both cosine recall and MMR pairwise similarity.
	docVecs := make([]map[string]float64, n)
	docNorms := make([]float64, n)
	gapVecs := make([]map[string]float64, n)
	gapNorms := make([]float64, n)
	for i := range fixtures {
		docVecs[i], docNorms[i] = tfidfVector(docTFs[i], tfidfIDF)
		gapVecs[i], gapNorms[i] = tfidfVector(gapTFs[i], tfidfIDF)
	}

	// Build multi-signal query texts from live project context.
	coreQueryText := strings.Join([]string{
		profile.Name,
		profile.Field,
		profile.ResearchQuestion,
		profile.GPUSpec,
		profile.CareerGoal,
		strings.Join(profile.PaperLimitations, " "),
		strings.Join(profile.ActiveTaskTexts, " "),
		strings.Join(profile.ExperimentAlerts, " "),
		strings.Join(profile.ExpandedTerms, " "),
	}, " ")
	coreTokens := tokenize(coreQueryText)
	coreTF := termFreq(coreTokens)
	coreVec, coreNorm := tfidfVector(coreTF, tfidfIDF)

	taskAlertText := strings.Join([]string{
		strings.Join(profile.ActiveTaskTexts, " "),
		strings.Join(profile.ExperimentAlerts, " "),
		profile.GPUSpec,
	}, " ")
	if len(profile.ExpandedTerms) > 0 {
		taskAlertText += " " + expandTextToEnglishTerms(taskAlertText)
	}
	taskVec, taskNorm := tfidfVector(termFreq(tokenize(taskAlertText)), tfidfIDF)

	limitationText := strings.Join([]string{
		strings.Join(profile.PaperLimitations, " "),
		profile.ResearchQuestion,
		profile.GPUSpec,
	}, " ")
	if len(profile.ExpandedTerms) > 0 {
		limitationText += " " + expandTextToEnglishTerms(limitationText)
	}
	limitVec, limitNorm := tfidfVector(termFreq(tokenize(limitationText)), tfidfIDF)

	existingTitles := make([]string, 0, len(profile.PaperTitles)+len(profile.AdoptedTitles))
	existingTitles = append(existingTitles, profile.PaperTitles...)
	existingTitles = append(existingTitles, profile.AdoptedTitles...)

	// Stage 1: Okapi BM25 + TF-IDF Cosine scores.
	bm25Scores := make([]float64, n)
	cosScores := make([]float64, n)
	matchedTermsList := make([][]string, n)

	maxBM25 := 0.0
	maxCos := 0.0
	for i := range fixtures {
		dl := float64(len(docTokens[i]))
		score := 0.0
		var hits []string
		for term := range coreTF {
			freq := float64(docTFs[i][term])
			if freq == 0 {
				continue
			}
			idf := bm25IDF[term]
			denom := freq + bm25K1*(1.0-bm25B+bm25B*(dl/avgDL))
			score += idf * (freq * (bm25K1 + 1.0)) / denom
			hits = append(hits, term)
		}
		sort.Strings(hits)
		matchedTermsList[i] = hits
		bm25Scores[i] = score
		if score > maxBM25 {
			maxBM25 = score
		}
		cos := cosineSim(coreVec, coreNorm, docVecs[i], docNorms[i])
		cosScores[i] = cos
		if cos > maxCos {
			maxCos = cos
		}
	}

	// Build human-readable matched domain/tag phrases (avoiding displaying raw internal bi-grams like "息检").
	coreLower := strings.ToLower(coreQueryText)
	for i, f := range fixtures {
		var displayHits []string
		seen := map[string]bool{}
		for _, phrase := range append(append([]string{}, f.Tags...), f.Domains...) {
			p := strings.TrimSpace(phrase)
			lp := strings.ToLower(p)
			if p == "" || lp == "通用" || lp == "general" || seen[lp] {
				continue
			}
			if strings.Contains(coreLower, lp) {
				seen[lp] = true
				displayHits = append(displayHits, p)
			}
		}
		if len(displayHits) > 0 {
			matchedTermsList[i] = displayHits
		} else {
			matchedTermsList[i] = nil
		}
	}

	// Build deterministic ranks for RRF fusion (only over matched documents with score > 0).
	bm25Ranks := rankPositive(bm25Scores, fixtures)
	cosRanks := rankPositive(cosScores, fixtures)

	rrfScores := make([]float64, n)
	maxRRF := 0.0
	for i := range fixtures {
		r := 0.0
		if bm25Ranks[i] > 0 {
			r += 1.0 / (rrfK + float64(bm25Ranks[i]))
		}
		if cosRanks[i] > 0 {
			r += 1.0 / (rrfK + float64(cosRanks[i]))
		}
		rrfScores[i] = r
		if r > maxRRF {
			maxRRF = r
		}
	}

	// Stage 2: Multi-factor academic reranking (including cross-domain shared-technique transfer).
	projDomain := recDetectProjectDomain(profile)
	projTechs := recExtractProfileTechniques(coreQueryText)
	candidates := make([]RankedRecommendation, n)
	primaryActiveTask := ""
	if len(profile.ActiveTaskCodes) > 0 {
		primaryActiveTask = profile.ActiveTaskCodes[0]
	}

	for i, f := range fixtures {
		rel := 0.0
		if maxRRF > 0 && rrfScores[i] > 0 {
			rrfNorm := rrfScores[i] / maxRRF
			rawBM25 := 0.0
			if maxBM25 > 0 {
				rawBM25 = bm25Scores[i] / maxBM25
			}
			rawCos := 0.0
			if maxCos > 0 {
				rawCos = cosScores[i] / maxCos
			}
			rel = 0.65*rrfNorm + 0.35*(0.5*rawBM25+0.5*rawCos)
		}

		fresh := freshnessScore(f.PubDate, f.RecType, now)
		taskCos := cosineSim(taskVec, taskNorm, docVecs[i], docNorms[i])
		taskScore := math.Min(1.0, taskCos*3.2)

		gapCos := cosineSim(limitVec, limitNorm, gapVecs[i], gapNorms[i])
		gapScore := math.Min(1.0, gapCos*3.2)

		dupPen := titleDuplicatePenalty(f.Title, existingTitles)

		isCross := f.IsCrossDomain || (projDomain != "" && f.DomainGroup != "" && f.DomainGroup != "skill" && f.DomainGroup != projDomain)
		sharedTechs := recMatchSharedTechniques(f, projTechs)
		transferScore := 0.0
		if isCross && len(sharedTechs) > 0 {
			transferScore = math.Min(1.0, 0.35*float64(len(sharedTechs))+0.25*gapScore+0.20*taskScore)
		}

		finalScore := weightRel*rel + weightFresh*fresh + weightTask*taskScore + weightGap*gapScore - dupPen
		if transferScore > 0 {
			crossScore := 0.42*transferScore + 0.25*rel + 0.15*fresh + 0.18*math.Max(taskScore, gapScore) - dupPen
			if crossScore > finalScore {
				finalScore = crossScore
			}
		}

		// Cold-start safety: general research skills retain a mild floor so MMR can pair them with domain papers.
		if isGeneralFixture(f) && rel == 0 && taskScore == 0 && dupPen == 0 {
			finalScore += 0.14
		}

		taskRef := f.DefaultTask
		if primaryActiveTask != "" {
			taskRef = primaryActiveTask
		}

		candidates[i] = RankedRecommendation{
			Fixture:          f,
			FinalScore:       finalScore,
			RelScore:         rel,
			FreshScore:       fresh,
			TaskScore:        taskScore,
			GapScore:         gapScore,
			TransferScore:    transferScore,
			DupPenalty:       dupPen,
			IsCrossDomain:    isCross && (len(sharedTechs) > 0 || f.IsCrossDomain),
			SharedTechniques: sharedTechs,
			MatchedTerms:     matchedTermsList[i],
			MatchedTask:      taskRef,
		}
		candidates[i].ExplainReason = buildExplainableReason(candidates[i])
	}

	// Stage 3: MMR (Maximal Marginal Relevance) greedy diversity reranking.
	// For sharing-portal feeds (topK >= 4), reserve balanced coverage for:
	// frontier papers, cross-domain same-technique transfer papers, and practical tutorials/skills.
	selectedIdx := make([]int, 0, topK)
	used := make([]bool, n)

	pickBestMMR := func(filter func(i int) bool) int {
		bestIdx := -1
		bestMMR := -math.MaxFloat64
		for i := range candidates {
			if used[i] {
				continue
			}
			if filter != nil && !filter(i) {
				continue
			}
			if candidates[i].DupPenalty > 0 && hasUnusedNonDuplicate(candidates, used) {
				continue
			}
			maxRedundancy := 0.0
			for _, sel := range selectedIdx {
				sim := 0.75 * cosineSim(docVecs[i], docNorms[i], docVecs[sel], docNorms[sel])
				if fixtures[i].RecType == fixtures[sel].RecType {
					sim += 0.25
				}
				if sim > maxRedundancy {
					maxRedundancy = sim
				}
			}
			mmr := mmrLambda*candidates[i].FinalScore - (1.0-mmrLambda)*maxRedundancy
			if len(selectedIdx) == 0 {
				mmr = candidates[i].FinalScore
			}
			if bestIdx == -1 || mmr > bestMMR+1e-12 || (math.Abs(mmr-bestMMR) <= 1e-12 && fixtures[i].Key < fixtures[bestIdx].Key) {
				bestIdx = i
				bestMMR = mmr
			}
		}
		if bestIdx != -1 {
			used[bestIdx] = true
			candidates[bestIdx].MMRScore = bestMMR
			selectedIdx = append(selectedIdx, bestIdx)
		}
		return bestIdx
	}

	if topK >= 4 {
		// Guided slots for the academic sharing feed:
		// 1) In-domain frontier paper; 2) Cross-domain same-technique paper; 3) Tutorial/skill; then fill via MMR.
		pickBestMMR(func(i int) bool {
			return fixtures[i].RecType == "frontier" && !candidates[i].IsCrossDomain
		})
		pickBestMMR(func(i int) bool {
			return candidates[i].IsCrossDomain && candidates[i].TransferScore > 0
		})
		pickBestMMR(func(i int) bool {
			return fixtures[i].RecType == "skill"
		})
		// Ensure a second practical tutorial (e.g. plotting + stats/profiler) when topK >= 6.
		if topK >= 6 {
			pickBestMMR(func(i int) bool {
				return fixtures[i].RecType == "frontier"
			})
			pickBestMMR(func(i int) bool {
				return fixtures[i].RecType == "skill"
			})
		}
	}

	for len(selectedIdx) < topK {
		if pickBestMMR(nil) == -1 {
			break
		}
	}

	out := make([]RankedRecommendation, 0, len(selectedIdx))
	for _, idx := range selectedIdx {
		out = append(out, candidates[idx])
	}
	return out
}

func rankPositive(scores []float64, fixtures []RecommendationFixture) []int {
	type pair struct {
		idx   int
		score float64
		key   string
	}
	var pos []pair
	for i, s := range scores {
		if s > 0 {
			pos = append(pos, pair{idx: i, score: s, key: fixtures[i].Key})
		}
	}
	sort.Slice(pos, func(i, j int) bool {
		if math.Abs(pos[i].score-pos[j].score) > 1e-12 {
			return pos[i].score > pos[j].score
		}
		return pos[i].key < pos[j].key
	})
	ranks := make([]int, len(scores))
	for r, p := range pos {
		ranks[p.idx] = r + 1
	}
	return ranks
}

func hasUnusedNonDuplicate(cands []RankedRecommendation, used []bool) bool {
	for i, c := range cands {
		if !used[i] && c.DupPenalty == 0 {
			return true
		}
	}
	return false
}

func buildExplainableReason(r RankedRecommendation) string {
	base := strings.TrimSpace(r.Fixture.DefaultReason)
	var signals []string
	if r.IsCrossDomain {
		domainNote := strings.TrimSpace(r.Fixture.DomainLabel)
		if domainNote != "" {
			signals = append(signals, "跨领域同技术借鉴（"+domainNote+"）")
		} else {
			signals = append(signals, "跨领域同技术借鉴")
		}
		if len(r.SharedTechniques) > 0 {
			labels := recFormatTechniqueLabels(r.SharedTechniques, 3)
			if len(labels) > 0 {
				signals = append(signals, "共通技术："+strings.Join(labels, "、"))
			}
		}
	}
	if r.MatchedTask != "" {
		signals = append(signals, "关联任务 "+r.MatchedTask)
	}
	if r.TaskScore >= 0.25 {
		signals = append(signals, "契合当前任务/实验告警")
	} else if r.GapScore >= 0.25 {
		signals = append(signals, "互补已读文献局限")
	}
	if !r.IsCrossDomain && len(r.MatchedTerms) > 0 {
		limit := len(r.MatchedTerms)
		if limit > 3 {
			limit = 3
		}
		signals = append(signals, "命中主题词："+strings.Join(r.MatchedTerms[:limit], "、"))
	}
	if len(signals) == 0 {
		return base
	}
	return fmt.Sprintf("%s：%s", strings.Join(signals, " · "), base)
}

func recDetectProjectDomain(profile ProjectProfile) string {
	text := strings.ToLower(profile.Name + " " + profile.Field + " " + profile.ResearchQuestion)
	rules := []struct {
		group    string
		keywords []string
	}{
		{"medical_cv", []string{"医学图像", "医学影像", "病灶", "器官分割", "ct", "mri", "biomedical", "medical image", "medsam"}},
		{"wireless_comm", []string{"无线通信", "信道", "mimo", "csi", "波束成形", "communications"}},
		{"industrial_cv", []string{"工业质检", "缺陷检测", "异常检测", "表面缺陷", "anomaly"}},
		{"graph_recsys", []string{"推荐系统", "图推荐", "协同过滤", "引文推荐", "recsys", "lightgcn"}},
		{"nlp", []string{"自然语言", "信息检索", "检索增强", "rag", "问答", "大语言模型", "重排序", "nlp", "llm"}},
	}
	for _, r := range rules {
		for _, kw := range r.keywords {
			if strings.Contains(text, kw) {
				return r.group
			}
		}
	}
	return ""
}

var recTechniqueKeywords = []struct {
	key      string
	label    string
	keywords []string
}{
	{"reranking", "重排序", []string{"重排", "rerank", "排序"}},
	{"distillation", "知识蒸馏", []string{"蒸馏", "distill", "压缩", "轻量"}},
	{"low-latency", "低延迟优化", []string{"延迟", "耗时", "latency", "加速", "低延迟", "80ms", "385ms"}},
	{"single-gpu", "单卡算力受限", []string{"单卡", "显存", "4090", "3090", "3060", "gpu", "vram"}},
	{"rag", "检索增强", []string{"检索增强", "rag", "问答", "溯源"}},
	{"hallucination", "防幻觉核验", []string{"幻觉", "事实一致", "hallucination", "证据核验", "依据"}},
	{"hybrid-retrieval", "混合检索", []string{"混合检索", "bm25", "召回", "检索", "retrieval"}},
	{"few-shot", "少样本学习", []string{"小样本", "少样本", "few-shot", "冷启动"}},
	{"prompt-tuning", "提示学习", []string{"提示", "prompt", "sam"}},
	{"segmentation", "语义分割", []string{"分割", "segmentation", "病灶", "边缘"}},
	{"ablation", "消融与复现", []string{"消融", "单变量", "对照", "复现", "随机种子"}},
	{"benchmark", "评测基准", []string{"评测", "基准", "benchmark", "对比"}},
	{"plotting", "科研绘图", []string{"绘图", "图表", "可视化", "plot"}},
	{"statistics", "统计检验", []string{"显著性", "p值", "统计检验", "wilcoxon"}},
}

func recExtractProfileTechniques(text string) map[string]bool {
	lower := strings.ToLower(text)
	out := make(map[string]bool)
	for _, item := range recTechniqueKeywords {
		for _, kw := range item.keywords {
			if strings.Contains(lower, kw) {
				out[item.key] = true
				break
			}
		}
	}
	return out
}

func recMatchSharedTechniques(f RecommendationFixture, projTechs map[string]bool) []string {
	if len(projTechs) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var matched []string
	for _, t := range f.Techniques {
		lt := strings.ToLower(strings.TrimSpace(t))
		if projTechs[lt] && !seen[lt] {
			seen[lt] = true
			matched = append(matched, lt)
		}
	}
	if len(matched) == 0 {
		// Also infer shared techniques from online paper title/abstract when explicit technique tags aren't preset.
		candTechs := recExtractProfileTechniques(f.Title + " " + f.Summary)
		for k := range candTechs {
			if projTechs[k] && !seen[k] {
				seen[k] = true
				matched = append(matched, k)
			}
		}
		sort.Strings(matched)
	}
	return matched
}

func recFormatTechniqueLabels(keys []string, limit int) []string {
	labelMap := make(map[string]string, len(recTechniqueKeywords))
	for _, item := range recTechniqueKeywords {
		labelMap[item.key] = item.label
	}
	out := make([]string, 0, limit)
	for _, k := range keys {
		if len(out) >= limit {
			break
		}
		if lbl, ok := labelMap[k]; ok {
			out = append(out, lbl)
		} else {
			out = append(out, k)
		}
	}
	return out
}
