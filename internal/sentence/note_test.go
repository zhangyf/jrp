package sentence

import (
	"testing"
	"time"
)

// 说明字段只做展示：出题要带出来，缩句池时不能丢。
func TestNotePassesThrough(t *testing.T) {
	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	bank := &SentenceBank{Sentences: []BankSentence{
		{ID: "1", Lesson: "第1课", Answer: "あ", Chinese: "A", Note: "礼貌体"},
		{ID: "2", Lesson: "第2课", Answer: "い", Chinese: "I", Note: "普通体"},
	}}
	out := BuildSentencePlan(bank, SentenceHistory{}, &SentenceWrong{}, today, 2)
	if len(out) != 2 {
		t.Fatalf("应出 2 句，实际 %d", len(out))
	}
	seen := map[string]string{}
	for _, p := range out {
		seen[p.Answer] = p.Note
	}
	if seen["あ"] != "礼貌体" || seen["い"] != "普通体" {
		t.Fatalf("说明没带出来: %v", seen)
	}
	pool := LimitByLesson(bank, 1)
	if len(pool.Sentences) != 1 || pool.Sentences[0].Note != "礼貌体" {
		t.Fatalf("缩句池后说明丢了: %+v", pool.Sentences)
	}
}
