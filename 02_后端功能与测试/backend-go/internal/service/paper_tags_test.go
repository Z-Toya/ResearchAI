package service

import (
	"reflect"
	"slices"
	"testing"
)

func TestExtractPaperTagsFromContent(t *testing.T) {
	tags := ExtractPaperTags("Unrelated filename", []Page{{No: 1, Text: "关键词：图嵌入；Data Provenance；LLM\n本文通过大语言模型和向量检索开展数据溯源研究。"}})
	for _, want := range []string{"图嵌入", "Data Provenance", "大语言模型", "向量检索"} {
		if !slices.Contains(tags, want) {
			t.Fatalf("missing %q in %v", want, tags)
		}
	}
	if len(tags) > MaxPaperTags || len(tags) != len(slices.Compact(slices.Sorted(slices.Values(tags)))) {
		t.Fatal(tags)
	}
	if got := ExtractPaperTags("大语言模型与文献综述", []Page{{No: 1, Text: "A short neutral document."}}); len(got) != 0 {
		t.Fatalf("tags invented from title: %v", got)
	}
	if got := ExtractPaperTags("title", []Page{{No: 1, Text: "A paragraph describes a fragment."}}); slices.Contains(got, "检索增强生成") {
		t.Fatalf("substring matched an acronym: %v", got)
	}
	if got := ExtractPaperTags("大语言模型", nil); got == nil || len(got) != 0 {
		t.Fatalf("empty text: %v", got)
	}
	if !reflect.DeepEqual(tags, ExtractPaperTags("Unrelated filename", []Page{{No: 1, Text: "关键词：图嵌入；Data Provenance；LLM\n本文通过大语言模型和向量检索开展数据溯源研究。"}})) {
		t.Fatal("unstable extraction")
	}
}

func TestExtractPaperTagsEnglishAndLimit(t *testing.T) {
	tags := ExtractPaperTags("", []Page{{No: 1, Text: "Key words: genomics; protein; federated learning; medical imaging; few-shot; computer vision; deep learning; image segmentation\nGenomics and protein studies."}})
	if len(tags) != MaxPaperTags {
		t.Fatal(tags)
	}
	for _, want := range []string{"基因组学", "蛋白质", "联邦学习"} {
		if !slices.Contains(tags, want) {
			t.Fatalf("missing %s: %v", want, tags)
		}
	}
	unknown := ExtractPaperTags("", []Page{{No: 1, Text: "polymerase polymerase polymerase studies the enzyme."}})
	if !slices.Contains(unknown, "polymerase") {
		t.Fatalf("unseen English domain lost: %v", unknown)
	}
}
