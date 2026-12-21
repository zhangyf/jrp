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

func TestLimitReviewByLesson(t *testing.T) {
	bank := &ReviewBank{Sentences: []ReviewSentence{
		{ID: "R1", Lesson: "第1课", Word: "あ", Answer: "あです。"},
		{ID: "R2", Lesson: "第29课", Word: "い", Answer: "いです。"},
		{ID: "R3", Lesson: "第30课", Word: "う", Answer: "うです。"},
		{ID: "R4", Lesson: "单元末", Word: "え", Answer: "えです。"}, // 提不出课号，保留
		{ID: "R5", Lesson: "", Word: "お", Answer: "おです。"},    // 空课号，保留
	}}
	got := LimitReviewByLesson(bank, 29)
	if len(got.Sentences) != 4 {
		t.Fatalf("应剩 4 句，实际 %d", len(got.Sentences))
	}
	if got.Sentences[2].ID != "R4" || got.Sentences[3].ID != "R5" {
		t.Fatal("单元末 / 空课号的汇总句被误删")
	}
	for _, s := range got.Sentences {
		if s.ID == "R3" {
			t.Fatal("第30课的变形句该被挡在 29 课进度之外")
		}
	}
	if len(bank.Sentences) != 5 {
		t.Fatal("原回炉库被改了，必须返回副本")
	}
	if LimitReviewByLesson(bank, 0) != bank {
		t.Fatal("maxLesson=0 应原样返回（CLI 自检不限制）")
	}
	if LimitReviewByLesson(nil, 30) != nil {
		t.Fatal("nil 库应原样返回")
	}
}
