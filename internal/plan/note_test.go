package plan

import (
	"context"
	"testing"
	"time"

	"github.com/zhangyf/jrp/internal/planconfig"
	"github.com/zhangyf/jrp/internal/sentence"
)

// 历史错句重出：原句不在主句库、只在回炉库里，说明也要能补上。
func TestComposeSentencesFillsNoteFromReviewBank(t *testing.T) {
	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	store := &fakeSentenceStore{
		bank: &sentence.SentenceBank{Sentences: []sentence.BankSentence{
			{ID: "L1", Lesson: "第1课", Answer: "あ", Chinese: "A", Note: "礼貌体"},
		}},
		hist: sentence.SentenceHistory{},
		wrong: &sentence.SentenceWrong{Sentences: []sentence.WrongSentence{
			{Answer: "い", Chinese: "I", Status: "open", NextDue: "2026-12-20"},
		}},
		review: &sentence.ReviewBank{Sentences: []sentence.ReviewSentence{
			{ID: "R1", Word: "い", Answer: "い", Chinese: "I", Note: "普通体"},
		}},
	}
	meta := &fakeMeta{cfg: planconfig.PlanConfig{SentenceBaseCount: 1}}
	res, err := ComposeSentences(context.Background(), store, meta, Params{Today: today})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sentences) == 0 || res.Sentences[0].Note != "普通体" {
		t.Fatalf("错句说明没补上: %+v", res.Sentences)
	}
}
