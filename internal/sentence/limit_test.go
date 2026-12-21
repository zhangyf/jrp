package sentence

import "testing"

func TestLimitByLesson(t *testing.T) {
	bank := &SentenceBank{Sentences: []BankSentence{
		{ID: "1", Lesson: "第1课", Answer: "あ"},
		{ID: "2", Lesson: "第4课", Answer: "い"},
		{ID: "3", Lesson: "第25课", Answer: "う"},
		{ID: "4", Lesson: "单元末", Answer: "え"}, // 提不出课号，保留
	}}
	got := LimitByLesson(bank, 4)
	if len(got.Sentences) != 3 {
		t.Fatalf("应剩 3 句，实际 %d", len(got.Sentences))
	}
	if got.Sentences[2].ID != "4" {
		t.Fatalf("单元末汇总句被误删")
	}
	if len(bank.Sentences) != 4 {
		t.Fatal("原句库被改了，LimitByLesson 必须返回副本")
	}
	if LimitByLesson(bank, 0) != bank {
		t.Fatal("maxLesson=0 应原样返回")
	}
}
