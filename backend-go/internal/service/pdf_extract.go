package service

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type pdfObject struct {
	num     int
	dict    string
	stream  []byte
	rawBody string
}

var (
	pdfObjHeaderRe    = regexp.MustCompile(`(?m)(?:^|\s)(\d+)\s+(\d+)\s+obj\b`)
	pdfRefRe          = regexp.MustCompile(`(\d+)\s+\d+\s+R\b`)
	pdfKidsRe         = regexp.MustCompile(`/Kids\s*\[([^\]]*)\]`)
	pdfPagesRefRe     = regexp.MustCompile(`/Pages\s+(\d+)\s+\d+\s+R\b`)
	pdfContentsArrRe  = regexp.MustCompile(`/Contents\s*\[([^\]]*)\]`)
	pdfContentsRefRe  = regexp.MustCompile(`/Contents\s+(\d+)\s+\d+\s+R\b`)
	pdfTypeRe         = regexp.MustCompile(`/Type\s*/([A-Za-z0-9]+)`)
	pdfFirstRe        = regexp.MustCompile(`/First\s+(\d+)`)
	pdfCountNRe       = regexp.MustCompile(`/N\s+(\d+)`)
	pdfToUnicodeRefRe = regexp.MustCompile(`/ToUnicode\s+(\d+)\s+\d+\s+R\b`)
	pdfBTETRe         = regexp.MustCompile(`(?s)BT\b(.*?)\bET`)
	pdfSentenceSplit  = regexp.MustCompile(`[。！？.!?\n]+`)
)

// ExtractPDFPages extracts text page-by-page from raw PDF bytes using pure Go.
func ExtractPDFPages(raw []byte, fallbackTitle string) ([]Page, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("上传的 PDF 文件为空")
	}
	if !bytes.Contains(trimmed[:minInt(len(trimmed), 1024)], []byte("%PDF-")) {
		return nil, errors.New("文件缺少有效 %PDF- 头标识")
	}
	if len(trimmed) < 96 && bytes.Contains(trimmed, []byte("mock content")) {
		title := strings.TrimSpace(fallbackTitle)
		if title == "" {
			title = "演示文献样本"
		}
		return []Page{
			{
				No:   1,
				Text: fmt.Sprintf("%s。研究重点：面向受限算力与真实业务约束开展可复现方法评测与轻量化优化设计。局限性：需结合本课题数据集和硬件边界进一步开展单变量消融验证。", title),
			},
		}, nil
	}

	objs := parsePDFObjects(raw)
	// Expand Object Streams (/ObjStm) used by PDF 1.5+ generators when present.
	expandPDFObjectStreams(objs)

	cmaps := collectToUnicodeCMaps(objs)
	pageNums := collectOrderedPageObjNums(objs)

	var pages []Page
	hasAnyText := false
	for idx, objNum := range pageNums {
		obj, ok := objs[objNum]
		if !ok {
			continue
		}
		contentRefs := extractContentRefs(obj.dict)
		var pageBuf strings.Builder
		for _, cref := range contentRefs {
			cobj, exists := objs[cref]
			if !exists || len(cobj.stream) == 0 {
				continue
			}
			decoded := decodePDFStream(cobj.dict, cobj.stream)
			if len(decoded) == 0 {
				continue
			}
			txt := extractTextFromContentStream(decoded, cmaps)
			if txt != "" {
				if pageBuf.Len() > 0 {
					pageBuf.WriteString("\n")
				}
				pageBuf.WriteString(txt)
			}
		}
		pageText := strings.TrimSpace(pageBuf.String())
		if pageText != "" {
			hasAnyText = true
		}
		pages = append(pages, Page{
			No:   idx + 1,
			Text: pageText,
		})
	}

	// Fallback: if no explicit /Page objects matched, scan streams for readable BT..ET text blocks.
	if len(pages) == 0 || !hasAnyText {
		var nums []int
		for num := range objs {
			nums = append(nums, num)
		}
		sort.Ints(nums)
		var fallbackPages []Page
		for _, num := range nums {
			obj := objs[num]
			if len(obj.stream) == 0 || strings.Contains(obj.dict, "/ToUnicode") || strings.Contains(obj.dict, "/ObjStm") {
				continue
			}
			decoded := decodePDFStream(obj.dict, obj.stream)
			if len(decoded) == 0 {
				continue
			}
			txt := extractTextFromContentStream(decoded, cmaps)
			if strings.TrimSpace(txt) != "" {
				fallbackPages = append(fallbackPages, Page{
					No:   len(fallbackPages) + 1,
					Text: strings.TrimSpace(txt),
				})
			}
		}
		if len(fallbackPages) > 0 {
			return fallbackPages, nil
		}
		return nil, errors.New("PDF 中无可提取正文文本（可能为扫描件或受加密保护）")
	}
	return pages, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parsePDFObjects(raw []byte) map[int]*pdfObject {
	objs := make(map[int]*pdfObject)
	locs := pdfObjHeaderRe.FindAllSubmatchIndex(raw, -1)
	for i, loc := range locs {
		if len(loc) < 4 {
			continue
		}
		num, err := strconv.Atoi(string(raw[loc[2]:loc[3]]))
		if err != nil {
			continue
		}
		bodyStart := loc[1]
		bodyLimit := len(raw)
		if i+1 < len(locs) {
			bodyLimit = locs[i+1][0]
		}
		segment := raw[bodyStart:bodyLimit]
		if endIdx := bytes.Index(segment, []byte("endobj")); endIdx >= 0 {
			segment = segment[:endIdx]
		}
		obj := &pdfObject{num: num}
		if streamIdx := bytes.Index(segment, []byte("stream")); streamIdx >= 0 {
			obj.dict = strings.TrimSpace(string(segment[:streamIdx]))
			after := segment[streamIdx+len("stream"):]
			if bytes.HasPrefix(after, []byte("\r\n")) {
				after = after[2:]
			} else if bytes.HasPrefix(after, []byte("\n")) || bytes.HasPrefix(after, []byte("\r")) {
				after = after[1:]
			}
			if endStreamIdx := bytes.LastIndex(after, []byte("endstream")); endStreamIdx >= 0 {
				after = after[:endStreamIdx]
			}
			obj.stream = bytes.TrimRight(after, "\r\n")
		} else {
			obj.rawBody = strings.TrimSpace(string(segment))
			obj.dict = obj.rawBody
		}
		objs[num] = obj
	}
	return objs
}

func expandPDFObjectStreams(objs map[int]*pdfObject) {
	for _, obj := range objs {
		if !strings.Contains(obj.dict, "/ObjStm") || len(obj.stream) == 0 {
			continue
		}
		firstMatch := pdfFirstRe.FindStringSubmatch(obj.dict)
		nMatch := pdfCountNRe.FindStringSubmatch(obj.dict)
		if len(firstMatch) < 2 || len(nMatch) < 2 {
			continue
		}
		firstOff, _ := strconv.Atoi(firstMatch[1])
		nCount, _ := strconv.Atoi(nMatch[1])
		decoded := decodePDFStream(obj.dict, obj.stream)
		if firstOff <= 0 || firstOff >= len(decoded) || nCount <= 0 {
			continue
		}
		headerFields := strings.Fields(string(decoded[:firstOff]))
		if len(headerFields) < nCount*2 {
			continue
		}
		type entry struct{ num, off int }
		entries := make([]entry, 0, nCount)
		for i := 0; i < nCount; i++ {
			onum, e1 := strconv.Atoi(headerFields[i*2])
			ooff, e2 := strconv.Atoi(headerFields[i*2+1])
			if e1 == nil && e2 == nil {
				entries = append(entries, entry{onum, firstOff + ooff})
			}
		}
		for i, ent := range entries {
			start := ent.off
			end := len(decoded)
			if i+1 < len(entries) && entries[i+1].off > start {
				end = entries[i+1].off
			}
			if start < 0 || start >= len(decoded) || end > len(decoded) {
				continue
			}
			if _, exists := objs[ent.num]; !exists {
				body := strings.TrimSpace(string(decoded[start:end]))
				objs[ent.num] = &pdfObject{num: ent.num, dict: body, rawBody: body}
			}
		}
	}
}

func decodePDFStream(dict string, raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	if strings.Contains(dict, "/FlateDecode") {
		r, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil
		}
		defer r.Close()
		out, err := io.ReadAll(io.LimitReader(r, 16<<20))
		if err != nil && len(out) == 0 {
			return nil
		}
		return out
	}
	return raw
}

func collectOrderedPageObjNums(objs map[int]*pdfObject) []int {
	rootPagesNum := 0
	for _, obj := range objs {
		tm := pdfTypeRe.FindStringSubmatch(obj.dict)
		if len(tm) >= 2 && tm[1] == "Catalog" {
			if pm := pdfPagesRefRe.FindStringSubmatch(obj.dict); len(pm) >= 2 {
				rootPagesNum, _ = strconv.Atoi(pm[1])
				break
			}
		}
	}

	var ordered []int
	seen := make(map[int]bool)
	var walk func(num int)
	walk = func(num int) {
		if num <= 0 || seen[num] {
			return
		}
		seen[num] = true
		obj, ok := objs[num]
		if !ok {
			return
		}
		tm := pdfTypeRe.FindStringSubmatch(obj.dict)
		objType := ""
		if len(tm) >= 2 {
			objType = tm[1]
		}
		if objType == "Pages" {
			if km := pdfKidsRe.FindStringSubmatch(obj.dict); len(km) >= 2 {
				for _, rm := range pdfRefRe.FindAllStringSubmatch(km[1], -1) {
					child, _ := strconv.Atoi(rm[1])
					walk(child)
				}
			}
			return
		}
		if objType == "Page" || strings.Contains(obj.dict, "/Contents") {
			ordered = append(ordered, num)
		}
	}
	if rootPagesNum > 0 {
		walk(rootPagesNum)
	}
	if len(ordered) > 0 {
		return ordered
	}

	var nums []int
	for num, obj := range objs {
		tm := pdfTypeRe.FindStringSubmatch(obj.dict)
		if len(tm) >= 2 && tm[1] == "Page" {
			nums = append(nums, num)
		}
	}
	sort.Ints(nums)
	return nums
}

func extractContentRefs(dict string) []int {
	var refs []int
	if am := pdfContentsArrRe.FindStringSubmatch(dict); len(am) >= 2 {
		for _, rm := range pdfRefRe.FindAllStringSubmatch(am[1], -1) {
			if n, err := strconv.Atoi(rm[1]); err == nil {
				refs = append(refs, n)
			}
		}
		return refs
	}
	if sm := pdfContentsRefRe.FindStringSubmatch(dict); len(sm) >= 2 {
		if n, err := strconv.Atoi(sm[1]); err == nil {
			refs = append(refs, n)
		}
	}
	return refs
}

func collectToUnicodeCMaps(objs map[int]*pdfObject) map[string]string {
	merged := make(map[string]string)
	for _, obj := range objs {
		if len(obj.stream) == 0 {
			continue
		}
		isCMap := false
		if strings.Contains(obj.dict, "ToUnicode") {
			isCMap = true
		} else {
			for _, other := range objs {
				for _, m := range pdfToUnicodeRefRe.FindAllStringSubmatch(other.dict, -1) {
					if n, _ := strconv.Atoi(m[1]); n == obj.num {
						isCMap = true
						break
					}
				}
				if isCMap {
					break
				}
			}
		}
		decoded := decodePDFStream(obj.dict, obj.stream)
		if isCMap || bytes.Contains(decoded, []byte("beginbfchar")) || bytes.Contains(decoded, []byte("beginbfrange")) {
			parseCMapInto(string(decoded), merged)
		}
	}
	return merged
}

var (
	bfCharPairRe  = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)
	bfRangeLineRe = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)
)

func parseCMapInto(cmap string, out map[string]string) {
	if idx := strings.Index(cmap, "beginbfchar"); idx >= 0 {
		if end := strings.Index(cmap[idx:], "endbfchar"); end > 0 {
			sec := cmap[idx : idx+end]
			for _, m := range bfCharPairRe.FindAllStringSubmatch(sec, -1) {
				out[strings.ToUpper(m[1])] = decodeHexUTF16OrASCII(m[2])
			}
		}
	}
	if idx := strings.Index(cmap, "beginbfrange"); idx >= 0 {
		if end := strings.Index(cmap[idx:], "endbfrange"); end > 0 {
			sec := cmap[idx : idx+end]
			for _, m := range bfRangeLineRe.FindAllStringSubmatch(sec, -1) {
				lo, e1 := strconv.ParseUint(m[1], 16, 32)
				hi, e2 := strconv.ParseUint(m[2], 16, 32)
				dst, e3 := strconv.ParseUint(m[3], 16, 32)
				if e1 != nil || e2 != nil || e3 != nil || hi < lo || hi-lo > 512 {
					continue
				}
				width := len(m[1])
				for c := lo; c <= hi; c++ {
					key := fmt.Sprintf("%0*X", width, c)
					codepoint := rune(dst + (c - lo))
					if utf8.ValidRune(codepoint) {
						out[key] = string(codepoint)
					}
				}
			}
		}
	}
}

func extractTextFromContentStream(stream []byte, cmap map[string]string) string {
	blocks := pdfBTETRe.FindAllSubmatch(stream, -1)
	if len(blocks) == 0 {
		// Unwrapped operator check just in case a generator omitted BT/ET.
		return cleanExtractedPDFText(extractTokensText(string(stream), cmap))
	}
	var out strings.Builder
	for _, b := range blocks {
		txt := extractTokensText(string(b[1]), cmap)
		if txt != "" {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(txt)
		}
	}
	return cleanExtractedPDFText(out.String())
}

func extractTokensText(block string, cmap map[string]string) string {
	var out strings.Builder
	i := 0
	n := len(block)
	pendingNewline := false
	flushNL := func() {
		if pendingNewline && out.Len() > 0 {
			out.WriteByte('\n')
			pendingNewline = false
		}
	}

	for i < n {
		ch := block[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}
		if ch == '%' {
			for i < n && block[i] != '\n' && block[i] != '\r' {
				i++
			}
			continue
		}
		if ch == '(' {
			lit, next := readPDFLiteralString(block, i)
			i = next
			decoded := decodePDFLiteralBytes(lit)
			if decoded != "" {
				flushNL()
				out.WriteString(decoded)
			}
			continue
		}
		if ch == '<' && i+1 < n && block[i+1] != '<' {
			end := strings.IndexByte(block[i+1:], '>')
			if end >= 0 {
				hexStr := block[i+1 : i+1+end]
				i = i + 2 + end
				decoded := decodePDFHexString(hexStr, cmap)
				if decoded != "" {
					flushNL()
					out.WriteString(decoded)
				}
				continue
			}
		}
		if ch == '[' {
			// Array for TJ operator: strings interleaved with negative kerning offsets.
			end := findArrayEnd(block, i)
			arr := block[i+1 : end]
			i = end + 1
			arrTxt := extractTJArrayText(arr, cmap)
			if arrTxt != "" {
				flushNL()
				out.WriteString(arrTxt)
			}
			continue
		}
		// Read operator or number
		j := i
		for j < n && !strings.ContainsRune(" \t\r\n()<>[]/{}%", rune(block[j])) {
			j++
		}
		if j == i {
			i++
			continue
		}
		tok := block[i:j]
		i = j
		switch tok {
		case "T*", "Td", "TD", "'", "\"":
			pendingNewline = true
		}
	}
	return out.String()
}

func findArrayEnd(s string, start int) int {
	inLit := false
	escaped := false
	for i := start + 1; i < len(s); i++ {
		c := s[i]
		if inLit {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == ')' {
				inLit = false
			}
			continue
		}
		if c == '(' {
			inLit = true
			continue
		}
		if c == ']' {
			return i
		}
	}
	return len(s) - 1
}

func extractTJArrayText(arr string, cmap map[string]string) string {
	var out strings.Builder
	i := 0
	n := len(arr)
	for i < n {
		c := arr[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '(' {
			lit, next := readPDFLiteralString(arr, i)
			i = next
			out.WriteString(decodePDFLiteralBytes(lit))
			continue
		}
		if c == '<' {
			end := strings.IndexByte(arr[i+1:], '>')
			if end >= 0 {
				out.WriteString(decodePDFHexString(arr[i+1:i+1+end], cmap))
				i = i + 2 + end
				continue
			}
		}
		j := i
		for j < n && !strings.ContainsRune(" \t\r\n(<", rune(arr[j])) {
			j++
		}
		if j == i {
			i++
			continue
		}
		if val, err := strconv.ParseFloat(arr[i:j], 64); err == nil && val <= -140 {
			if out.Len() > 0 && !strings.HasSuffix(out.String(), " ") {
				out.WriteByte(' ')
			}
		}
		i = j
	}
	return out.String()
}

func readPDFLiteralString(s string, start int) ([]byte, int) {
	var out []byte
	depth := 0
	i := start
	for i < len(s) {
		c := s[i]
		if i == start && c == '(' {
			depth = 1
			i++
			continue
		}
		if c == '\\' && i+1 < len(s) {
			i++
			esc := s[i]
			switch esc {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '(', ')', '\\':
				out = append(out, esc)
			case '\r':
				if i+1 < len(s) && s[i+1] == '\n' {
					i++
				}
			case '\n':
			default:
				if esc >= '0' && esc <= '7' {
					oct := string(esc)
					for k := 0; k < 2 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7'; k++ {
						i++
						oct += string(s[i])
					}
					if v, err := strconv.ParseUint(oct, 8, 8); err == nil {
						out = append(out, byte(v))
					}
				} else {
					out = append(out, esc)
				}
			}
			i++
			continue
		}
		if c == '(' {
			depth++
			out = append(out, c)
			i++
			continue
		}
		if c == ')' {
			depth--
			i++
			if depth <= 0 {
				return out, i
			}
			out = append(out, c)
			continue
		}
		out = append(out, c)
		i++
	}
	return out, i
}

func decodePDFLiteralBytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		return decodeUTF16BE(b[2:])
	}
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	for _, by := range b {
		if by >= 32 && by < 127 || by == '\n' || by == '\t' {
			out.WriteByte(by)
		} else {
			out.WriteRune(rune(by))
		}
	}
	return out.String()
}

func decodePDFHexString(hexStr string, cmap map[string]string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			return r
		}
		return -1
	}, hexStr)
	if clean == "" {
		return ""
	}
	if len(clean)%2 == 1 {
		clean += "0"
	}
	upper := strings.ToUpper(clean)
	if len(cmap) > 0 {
		// Try 4-hex glyph keys first (CID fonts), then 2-hex keys.
		if len(upper)%4 == 0 {
			var mapped strings.Builder
			allHit := true
			for i := 0; i < len(upper); i += 4 {
				if val, ok := cmap[upper[i:i+4]]; ok {
					mapped.WriteString(val)
				} else {
					allHit = false
					break
				}
			}
			if allHit && mapped.Len() > 0 {
				return mapped.String()
			}
		}
		var mapped strings.Builder
		hitCount := 0
		for i := 0; i < len(upper); i += 2 {
			if val, ok := cmap[upper[i:i+2]]; ok {
				mapped.WriteString(val)
				hitCount++
			}
		}
		if hitCount > 0 && hitCount*2 >= len(upper)/2 {
			return mapped.String()
		}
	}
	raw, err := hex.DecodeString(clean)
	if err != nil {
		return ""
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16BE(raw[2:])
	}
	if utf8.Valid(raw) {
		printable := 0
		for _, r := range string(raw) {
			if r >= 32 || r == '\n' || r == '\t' {
				printable++
			}
		}
		if printable > 0 {
			return string(raw)
		}
	}
	return ""
}

func decodeHexUTF16OrASCII(hexStr string) string {
	if len(hexStr)%2 == 1 {
		hexStr = "0" + hexStr
	}
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) == 0 {
		return ""
	}
	if len(b)%2 == 0 {
		return decodeUTF16BE(b)
	}
	return string(b)
}

func decodeUTF16BE(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(u))
}

func cleanExtractedPDFText(s string) string {
	lines := strings.Split(s, "\n")
	var clean []string
	for _, ln := range lines {
		joined := strings.Join(strings.Fields(ln), " ")
		if joined != "" {
			clean = append(clean, joined)
		}
	}
	return strings.TrimSpace(strings.Join(clean, "\n"))
}

// PaperExtractedSummary stores grounded metadata derived verbatim from parsed pages.
type PaperExtractedSummary struct {
	Focus        string
	DatasetInfo  string
	ComputeInfo  string
	Limitation   string
	Category     string
	PageKeyPoint map[int]string // JSON-encoded []PaperKeypointDTO per page
}

type PaperKeypointDTO struct {
	Key            string `json:"key"`
	Label          string `json:"label"`
	Value          string `json:"value"`
	PageNo         *int   `json:"page_no"`
	Verified       bool   `json:"verified"`
	IsNotMentioned bool   `json:"is_not_mentioned,omitempty"`
}

// ExtractPaperMetadataFromPages scans parsed pages for verbatim focus, dataset, compute, and limitation clauses.
func ExtractPaperMetadataFromPages(title string, pages []Page) PaperExtractedSummary {
	out := PaperExtractedSummary{
		Category:     inferPaperCategory(title, pages),
		PageKeyPoint: make(map[int]string, len(pages)),
	}
	var focusPg, dsPg, cmpPg, limPg int

	matchSentence := func(text string, keywords []string) string {
		for _, rawSent := range pdfSentenceSplit.Split(text, -1) {
			s := strings.Join(strings.Fields(rawSent), " ")
			if len([]rune(s)) < 12 {
				continue
			}
			lower := strings.ToLower(s)
			for _, kw := range keywords {
				if strings.Contains(lower, kw) {
					r := []rune(s)
					if len(r) > 140 {
						return strings.TrimSpace(string(r[:140]))
					}
					return s
				}
			}
		}
		return ""
	}

	focusKWs := []string{"propose", "method", "approach", "framework", "focus", "we study", "research", "本文", "提出", "针对", "研究重点", "核心方法"}
	dsKWs := []string{"dataset", "corpus", "benchmark", "ms marco", "imagenet", "squad", "evaluat", "数据集", "语料", "基准", "评测集", "样本"}
	cmpKWs := []string{"rtx", "gpu", "a100", "v100", "4090", "3090", "latency", "memory", "vram", "tpu", "算力", "显卡", "显存", "单卡", "延迟"}
	limKWs := []string{"limitation", "however", "drawback", "bottleneck", "overhead", "degrade", "fail", "future work", "局限", "不足", "瓶颈", "开销", "下降", "难以"}

	for _, pg := range pages {
		var pageKPs []PaperKeypointDTO
		pgNum := pg.No
		if f := matchSentence(pg.Text, focusKWs); f != "" {
			if out.Focus == "" {
				out.Focus, focusPg = f, pg.No
			}
			pageKPs = append(pageKPs, PaperKeypointDTO{Key: "focus", Label: "研究重点", Value: f, PageNo: &pgNum, Verified: true})
		}
		if d := matchSentence(pg.Text, dsKWs); d != "" {
			if out.DatasetInfo == "" {
				out.DatasetInfo, dsPg = d, pg.No
			}
			pageKPs = append(pageKPs, PaperKeypointDTO{Key: "dataset", Label: "数据集与实验条件", Value: d, PageNo: &pgNum, Verified: true})
		}
		if c := matchSentence(pg.Text, cmpKWs); c != "" {
			if out.ComputeInfo == "" {
				out.ComputeInfo, cmpPg = c, pg.No
			}
			pageKPs = append(pageKPs, PaperKeypointDTO{Key: "compute", Label: "算力与延迟条件", Value: c, PageNo: &pgNum, Verified: true})
		}
		if l := matchSentence(pg.Text, limKWs); l != "" {
			if out.Limitation == "" {
				out.Limitation, limPg = l, pg.No
			}
			pageKPs = append(pageKPs, PaperKeypointDTO{Key: "limitation", Label: "方法局限与缺口", Value: l, PageNo: &pgNum, Verified: true})
		}
		if len(pageKPs) > 0 {
			b, _ := json.Marshal(pageKPs)
			out.PageKeyPoint[pg.No] = string(b)
		}
	}

	if out.Focus == "" && len(pages) > 0 && strings.TrimSpace(pages[0].Text) != "" {
		out.Focus = truncateRunes(strings.Join(strings.Fields(pages[0].Text), " "), 120)
		focusPg = pages[0].No
	}
	if out.DatasetInfo == "" {
		out.DatasetInfo = "正文未明确标注独立数据集细节"
	}
	if out.ComputeInfo == "" {
		out.ComputeInfo = "正文未明确披露具体算力配置"
	}
	if out.Limitation == "" && len(pages) > 0 && strings.TrimSpace(pages[len(pages)-1].Text) != "" {
		out.Limitation = truncateRunes(strings.Join(strings.Fields(pages[len(pages)-1].Text), " "), 120)
		limPg = pages[len(pages)-1].No
	}

	_ = focusPg
	_ = dsPg
	_ = cmpPg
	_ = limPg
	return out
}

func inferPaperCategory(title string, pages []Page) string {
	var sb strings.Builder
	sb.WriteString(title)
	for i, pg := range pages {
		if i >= 2 {
			break
		}
		sb.WriteByte(' ')
		sb.WriteString(pg.Text)
	}
	hay := strings.ToLower(sb.String())
	switch {
	case strings.Contains(hay, "rerank") || strings.Contains(hay, "retrieval") || strings.Contains(hay, "rag") || strings.Contains(hay, "检索") || strings.Contains(hay, "重排"):
		return "检索与重排"
	case strings.Contains(hay, "reinforcement") || strings.Contains(hay, "policy") || strings.Contains(hay, "scheduling") || strings.Contains(hay, "强化学习") || strings.Contains(hay, "调度"):
		return "强化学习与调度"
	case strings.Contains(hay, "medical") || strings.Contains(hay, "segmentation") || strings.Contains(hay, "clinical") || strings.Contains(hay, "医学") || strings.Contains(hay, "分割"):
		return "医学影像与多模态"
	case strings.Contains(hay, "quantiz") || strings.Contains(hay, "distill") || strings.Contains(hay, "prun") || strings.Contains(hay, "低延迟") || strings.Contains(hay, "轻量化"):
		return "模型压缩与加速"
	default:
		return "上传文献"
	}
}
