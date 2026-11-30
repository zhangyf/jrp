package sentence

import (
	"testing"

	"github.com/zhangyf/jrp/internal/archive"
	"github.com/zhangyf/jrp/internal/review"
)

func TestWeakWords(t *testing.T) {
	arc := &archive.Archive{Groups: []review.WordGroup{{Words: []review.Word{
		{Word: "A", ConsecutiveCorrect: 0, Status: "🔴待巩固"},  // 上次错
		{Word: "B", ConsecutiveCorrect: 0, Status: "🔄待测试"},  // 首次测试
		{Word: "C", ConsecutiveCorrect: 3, Status: "🟢已掌握"},  // 熟词
		{Word: "D", ConsecutiveCorrect: 1, Status: "🟡基本掌握"}, // 连对 1 次，不算弱
		{Word: "", ConsecutiveCorrect: 0, Status: "🔄待测试"},   // 空词形跳过
	}}}}
	got := WeakWords(arc)
	if len(got) != 2 || !got["A"] || !got["B"] {
		t.Fatalf("WeakWords = %+v, want {A,B}", got)
	}
	if got["C"] || got["D"] {
		t.Fatalf("熟词不该进弱词集合：%+v", got)
	}
	if WeakWords(nil) != nil {
		t.Fatal("arc=nil 应返回 nil（调用方按没有弱词处理）")
	}
}

func mkReview(id, word, ans string) ReviewSentence {
	return ReviewSentence{ID: id, Word: word, Answer: ans, Prototype: "原型 " + id + "。"}
}

func TestBuildReviewSentencesWeakQuotaZeroUnchanged(t *testing.T) {
	bank := bankOf(
		mkReview("R1", "熟1", "熟1の文。"),
		mkReview("R2", "弱1", "弱1の文。"),
		mkReview("R3", "熟2", "熟2の文。"),
	)
	weak := map[string]bool{"弱1": true}
	old := BuildReviewSentences(bank, nil, nil, testToday, 3, nil, 0, nil, 0)
	neu := BuildReviewSentencesWithWeak(bank, nil, nil, testToday, 3, nil, 0, nil, 0, weak, 0)
	if len(old) != len(neu) {
		t.Fatalf("quota=0 题量变了：old %d / new %d", len(old), len(neu))
	}
	for i := range old {
		if old[i].ID != neu[i].ID {
			t.Fatalf("quota=0 顺序变了：第 %d 条 old=%s new=%s", i, old[i].ID, neu[i].ID)
		}
	}
	// weak 非空但 quota=0 也必须逐字等价（这是回滚开关）
	neu2 := BuildReviewSentencesWithWeak(bank, nil, nil, testToday, 3, nil, 30, nil, 0, weak, 0)
	old2 := BuildReviewSentences(bank, nil, nil, testToday, 3, nil, 30, nil, 0)
	for i := range old2 {
		if old2[i].ID != neu2[i].ID {
			t.Fatalf("带 minIdleDays 时 quota=0 也应等价：第 %d 条", i)
		}
	}
}

func TestBuildReviewSentencesWeakFirst(t *testing.T) {
	bank := bankOf(
		mkReview("R1", "熟1", "熟1の文。"),
		mkReview("R2", "熟2", "熟2の文。"),
		mkReview("R3", "弱1", "弱1の文。"),
		mkReview("R4", "弱2", "弱2の文。"),
	)
	weak := map[string]bool{"弱1": true, "弱2": true}
	got := BuildReviewSentencesWithWeak(bank, nil, nil, testToday, 4, nil, 0, nil, 0, weak, 2)
	if len(got) != 4 {
		t.Fatalf("题量不能缩水：got %d, want 4", len(got))
	}
	if got[0].ID != "R3" || got[1].ID != "R4" {
		t.Fatalf("弱词句应排最前：%+v", []string{got[0].ID, got[1].ID})
	}
}

func TestBuildReviewSentencesWeakBypassesIdleFilter(t *testing.T) {
	// 弱词刚复习过（闲置 2 天 < 30），原来的闲置过滤会把它挡掉；
	// 新函数必须豁免，否则补再多句子也永远挑不出来。
	bank := bankOf(
		mkReview("R1", "弱", "弱の文。"),
		mkReview("R2", "熟", "熟の文。"),
	)
	arc := &archive.Archive{Groups: []review.WordGroup{{Words: []review.Word{
		{Word: "弱", LastReview: "11/01", ConsecutiveCorrect: 0, Status: "🔴待巩固"},
		{Word: "熟", LastReview: "10/04", ConsecutiveCorrect: 4, Status: "🟢已掌握"},
	}}}}
	old := BuildReviewSentences(bank, nil, arc, testToday, 10, nil, 30, nil, 0)
	if len(old) != 1 || old[0].ID != "R2" {
		t.Fatalf("改造前应只剩熟词句，got %+v", old)
	}
	got := BuildReviewSentencesWithWeak(bank, nil, arc, testToday, 10, nil, 30, nil, 0,
		WeakWords(arc), 8)
	if len(got) != 2 {
		t.Fatalf("弱词该豁免闲置过滤，got %d 句：%+v", len(got), got)
	}
	if got[0].ID != "R1" {
		t.Fatalf("弱词句应排最前，got %+v", got)
	}
}

func TestBuildReviewSentencesWeakQuotaCapped(t *testing.T) {
	bank := bankOf(
		mkReview("R1", "弱1", "弱1の文。"),
		mkReview("R2", "弱2", "弱2の文。"),
		mkReview("R3", "弱3", "弱3の文。"),
	)
	weak := map[string]bool{"弱1": true, "弱2": true, "弱3": true}
	got := BuildReviewSentencesWithWeak(bank, nil, nil, testToday, 2, nil, 0, nil, 0, weak, 50)
	if len(got) != 2 {
		t.Fatalf("quota 超过 n 也不能超题量，got %d", len(got))
	}
}
