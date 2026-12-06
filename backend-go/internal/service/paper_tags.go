package service

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"researchai/internal/model"
)

const PaperTagVersion = 1
const MaxPaperTags = 6

// Concepts are normalized across Chinese/English spellings. Unknown author keywords
// are retained too, so extraction is not limited to this scientific vocabulary.
var tagConcepts = []struct{ label, aliases string }{
	{"大语言模型", "大语言模型|大模型|large language model|large language models|llm|llms"},
	{"文献综述", "文献综述|文献阅读|阅读综述|literature review|systematic review"},
	{"信息检索", "信息检索|检索评估|检索评测|information retrieval|retrieval"},
	{"检索增强生成", "检索增强生成|检索增强问答|retrieval augmented generation|retrieval-augmented generation|rag"},
	{"查询重写", "查询重写|query rewriting|query rewrite|query reformulation"},
	{"重排序", "重排序|重排模型|reranking|re-ranking|reranker"},
	{"知识蒸馏", "知识蒸馏|蒸馏|knowledge distillation"},
	{"低资源", "低资源|受限算力|单卡算力|low resource|low-resource|resource constrained|resource-constrained"},
	{"向量检索", "向量检索|向量数据库|vector retrieval|vector search|dense retrieval"},
	{"文档分块", "文档分块|文档切片|切片粒度|text chunking|document chunking"},
	{"知识库", "知识库|knowledge base|knowledge bases"},
	{"知识图谱", "知识图谱|knowledge graph|knowledge graphs"},
	{"提示工程", "提示工程|提示词|prompt engineering|prompting"},
	{"科研规划", "科研规划|研究规划|research planning"},
	{"多步推理", "多步推理|多步查询|查询拆解|multi-hop|multihop|multi-step reasoning"},
	{"多模态", "多模态|跨模态|multimodal|multi-modal|cross-modal"},
	{"自然语言处理", "自然语言处理|natural language processing|nlp"},
	{"机器学习", "机器学习|machine learning"},
	{"深度学习", "深度学习|deep learning"},
	{"强化学习", "强化学习|reinforcement learning"},
	{"迁移学习", "迁移学习|transfer learning|domain adaptation|领域适配"},
	{"小样本学习", "小样本|少样本|few-shot|few shot|low-shot"},
	{"零样本学习", "零样本|zero-shot|zero shot"},
	{"自监督学习", "自监督|self-supervised|self supervised"},
	{"对比学习", "对比学习|contrastive learning"},
	{"联邦学习", "联邦学习|federated learning"},
	{"图神经网络", "图神经网络|graph neural network|graph neural networks|gnn"},
	{"计算机视觉", "计算机视觉|computer vision"},
	{"图像分割", "图像分割|影像分割|image segmentation|semantic segmentation"},
	{"目标检测", "目标检测|object detection"},
	{"医学影像", "医学影像|medical imaging|medical image"},
	{"图像去噪", "图像去噪|去噪|image denoising|denoising"},
	{"三维重建", "三维重建|3d reconstruction"},
	{"时间序列", "时间序列|time series|time-series"},
	{"异常检测", "异常检测|anomaly detection|outlier detection"},
	{"推荐系统", "推荐系统|recommender system|recommendation system"},
	{"问答系统", "问答系统|question answering|question-answering"},
	{"文本分类", "文本分类|text classification"},
	{"情感分析", "情感分析|sentiment analysis"},
	{"文本摘要", "文本摘要|自动摘要|text summarization|document summarization"},
	{"机器翻译", "机器翻译|machine translation"},
	{"语音识别", "语音识别|speech recognition"},
	{"生成式人工智能", "生成式人工智能|generative ai|generative artificial intelligence"},
	{"扩散模型", "扩散模型|diffusion model|diffusion models"},
	{"模型微调", "微调|fine-tuning|fine tuning|finetuning|lora"},
	{"模型压缩", "模型压缩|model compression|quantization|模型量化"},
	{"可解释性", "可解释性|可解释人工智能|explainability|interpretability"},
	{"隐私保护", "隐私保护|差分隐私|differential privacy|privacy preserving"},
	{"数据增强", "数据增强|data augmentation"},
	{"消融实验", "消融实验|ablation study|ablation studies"},
	{"实验评估", "实验评估|实验评测|评测指标|experimental evaluation|benchmark evaluation"},
	{"可视化", "可视化|visualization|visualisation"},
	{"生物信息学", "生物信息学|bioinformatics"},
	{"基因组学", "基因组学|genomics|genomic"},
	{"蛋白质", "蛋白质|protein|proteins"},
	{"药物发现", "药物发现|药物筛选|drug discovery"},
	{"材料科学", "材料科学|materials science"},
	{"催化", "催化|catalysis|catalyst|catalysts"},
	{"锂离子电池", "锂离子电池|lithium-ion battery|lithium ion batteries"},
	{"钙钛矿", "钙钛矿|perovskite|perovskites"},
	{"光伏", "光伏|太阳能电池|photovoltaic|solar cell"},
	{"碳排放", "碳排放|碳中和|carbon emission|carbon emissions|carbon neutrality"},
	{"气候变化", "气候变化|climate change"},
	{"流体力学", "流体力学|fluid dynamics|fluid mechanics"},
	{"有限元分析", "有限元|finite element"},
	{"机器人", "机器人|robotics|robotic"},
	{"自动驾驶", "自动驾驶|autonomous driving|self-driving"},
	{"网络安全", "网络安全|cybersecurity|network security"},
	{"因果推断", "因果推断|causal inference"},
	{"优化算法", "优化算法|optimization algorithm|optimisation algorithm"},
	{"BM25", "bm25"},
	{"Transformer", "transformer|transformers"},
}

var authorKeywords = regexp.MustCompile(`(?im)^[\t ]*(?:关键词|关键字|key[\t -]*words?|index[\t -]*terms)[\t ]*[:：][\t ]*([^\r\n]{2,250})`)
var keywordSeparators = regexp.MustCompile(`[;,；，、|]+`)
var englishTerms = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]{2,27}`)
var tagStopwords = " a an and are as at be been being between both but by can could did do does each for from had has have how however into its itself may might more most much must new non nor not novel now of off once one only onto other our out over own per please paper papers proposed proposes propose approach approaches method methods model models research study studies result results scientific science than that the their them then there these they this those through thus two under use used uses using via was were what when where which while who will with within without would www http https com fig figure table tables section appendix abstract introduction conclusion conclusions references author authors keywords keyword evidence source page pages document documents content text based also such et al we you your data analysis experiment experiments"

func normalizeTag(value string) string {
	value = strings.Trim(strings.Join(strings.Fields(value), " "), " .。:：-–—•()（）[]【】\"'")
	if n := utf8.RuneCountInString(value); n < 2 || n > 30 || strings.ContainsAny(value, "@<>/\\") || len(strings.Fields(value)) > 6 {
		return ""
	}
	for _, r := range value {
		if unicode.IsLetter(r) {
			return value
		}
	}
	return ""
}

func asciiWord(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' }

func conceptCount(text, term string) int {
	count := 0
	for offset := 0; offset < len(text); {
		pos := strings.Index(text[offset:], term)
		if pos < 0 {
			break
		}
		pos += offset
		end := pos + len(term)
		bounded := true
		if asciiWord(term[0]) && pos > 0 && asciiWord(text[pos-1]) {
			bounded = false
		}
		if asciiWord(term[len(term)-1]) && end < len(text) && asciiWord(text[end]) {
			bounded = false
		}
		if bounded {
			count++
		}
		offset = end
	}
	return count
}

// ExtractPaperTags reads page text, never a filename/category alone. It is bounded,
// deterministic and needs no network call; an empty result is preferable to a made-up label.
func ExtractPaperTags(title string, pages []Page) []string {
	var body, firstPages strings.Builder
	remaining := 120000
	for i, page := range pages {
		text := []rune(page.Text)
		if len(text) > remaining {
			text = text[:remaining]
		}
		body.WriteString(string(text))
		body.WriteByte('\n')
		if i < 2 {
			firstPages.WriteString(string(text))
			firstPages.WriteByte('\n')
		}
		remaining -= len(text)
		if remaining <= 0 {
			break
		}
	}
	if strings.TrimSpace(body.String()) == "" {
		return []string{}
	}
	lowerBody := strings.ToLower(strings.Join(strings.Fields(body.String()), " "))
	lowerTitle := strings.ToLower(title)
	scores := map[string]int{}
	for _, line := range authorKeywords.FindAllStringSubmatch(firstPages.String(), 10) {
		for i, raw := range keywordSeparators.Split(line[1], -1) {
			label := normalizeTag(raw)
			if label == "" {
				continue
			}
			for _, concept := range tagConcepts {
				for _, alias := range strings.Split(concept.aliases, "|") {
					if strings.EqualFold(label, alias) {
						label = concept.label
						break
					}
				}
			}
			scores[label] = max(scores[label], 1000-i)
		}
	}
	for _, concept := range tagConcepts {
		count, inTitle := 0, 0
		for _, alias := range strings.Split(concept.aliases, "|") {
			count += conceptCount(lowerBody, alias)
			inTitle += conceptCount(lowerTitle, alias)
		}
		if count > 0 {
			scores[concept.label] += min(count, 12)*3 + min(inTitle, 3)*5
		}
	}
	// Repeated English terms provide a conservative fallback for unseen domains.
	if len(scores) < 3 {
		counts := map[string]int{}
		stop := " " + tagStopwords + " "
		for _, term := range englishTerms.FindAllString(lowerBody, -1) {
			if !strings.Contains(stop, " "+term+" ") && !strings.ContainsAny(term, "0123456789_") {
				counts[term]++
			}
		}
		for term, count := range counts {
			if count >= 3 && normalizeTag(term) != "" {
				known := false
				for _, concept := range tagConcepts {
					if scores[concept.label] > 0 {
						for _, alias := range strings.Split(concept.aliases, "|") {
							known = known || term == alias
						}
					}
				}
				if !known {
					scores[term] = min(count, 12)
				}
			}
		}
	}
	tags := make([]string, 0, len(scores))
	for label := range scores {
		tags = append(tags, label)
	}
	sort.Slice(tags, func(i, j int) bool {
		if scores[tags[i]] != scores[tags[j]] {
			return scores[tags[i]] > scores[tags[j]]
		}
		return tags[i] < tags[j]
	})
	if len(tags) > MaxPaperTags {
		tags = tags[:MaxPaperTags]
	}
	return tags
}

func EncodePaperTags(tags []string) string {
	if tags == nil {
		tags = []string{}
	}
	data, _ := json.Marshal(tags)
	return string(data)
}

func DecodePaperTags(raw string) []string {
	tags := []string{}
	if json.Unmarshal([]byte(raw), &tags) != nil || tags == nil {
		return []string{}
	}
	return tags
}

// Backfill one published paper per idle worker cycle. A version predicate prevents
// stale backfill from overwriting tags published by a concurrent parse or deletion.
func (s *PaperLibrary) BackfillTags(ctx context.Context) (bool, error) {
	var paper model.Paper
	err := s.DB.WithContext(ctx).Where("tags_version<? AND parse_status NOT IN ('deleted','deleting') AND (index_version>0 OR is_sample=TRUE)", PaperTagVersion).Order("id").Take(&paper).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var rows []model.PaperPage
	if err := s.DB.WithContext(ctx).Scopes(model.ScopeByProject(paper.ProjectID)).Where("paper_id=?", paper.ID).Order("page_no").Find(&rows).Error; err != nil {
		return false, err
	}
	pages := make([]Page, 0, len(rows))
	for _, row := range rows {
		pages = append(pages, Page{No: row.PageNo, Text: row.Content})
	}
	result := s.DB.WithContext(ctx).Model(&model.Paper{}).Scopes(model.ScopeByProject(paper.ProjectID)).
		Where("id=? AND index_version=? AND tags_version<? AND parse_status NOT IN ('deleted','deleting')", paper.ID, paper.IndexVersion, PaperTagVersion).
		Updates(map[string]any{"tags_json": EncodePaperTags(ExtractPaperTags(paper.Title, pages)), "tags_version": PaperTagVersion})
	return result.RowsAffected > 0, result.Error
}

func (s *PaperLibrary) SearchTags(ctx context.Context, project, query string) ([]SearchHit, error) {
	out := []SearchHit{}
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || len(query) > 8000 {
		return out, ErrInvalidSearch
	}
	papers, err := s.List(ctx, project)
	if err != nil {
		return nil, err
	}
	for _, paper := range papers {
		for _, tag := range paper.Tags {
			if strings.Contains(strings.ToLower(tag), query) {
				out = append(out, SearchHit{ID: "tag:" + paper.ID, Layer: "tag", TargetID: paper.ID, Label: paper.Code + " · " + paper.Title, PageNo: 1, Excerpt: "自动标签：" + strings.Join(paper.Tags, "、"), Tags: paper.Tags})
				break
			}
		}
		if len(out) == 50 {
			break
		}
	}
	return out, nil
}
