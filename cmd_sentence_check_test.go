package main

import "testing"

// 锚点词合法集合 = 个人档案词形 ∪ 共享教材词表词形（2026-12-21 学习计划分层）。
// 只测纯合并函数，不连 COS、不碰档案。
func TestMergeBankWords(t *testing.T) {
	dst := map[string]bool{"きまる(決まる)": true}
	wb := &WordBank{Items: []BankItem{
		{Word: "そろそろ", Book: "nj3_down", Lesson: 30},
		{Word: "ので", Book: "nj3_down", Lesson: 30},
		{Word: ""}, // 空词形不该进集合
	}}
	mergeBankWords(dst, wb)
	for _, w := range []string{"きまる(決まる)", "そろそろ", "ので"} {
		if !dst[w] {
			t.Errorf("合法锚点词 %q 丢了", w)
		}
	}
	if dst[""] {
		t.Error("空词形被并进集合")
	}
	if len(dst) != 3 {
		t.Fatalf("集合应正好 3 个词，实际 %d: %v", len(dst), dst)
	}
}

func TestMergeBankWordsNilBank(t *testing.T) {
	dst := map[string]bool{"あ": true}
	mergeBankWords(dst, nil)
	if len(dst) != 1 || !dst["あ"] {
		t.Fatalf("nil 词表应原样不动，实际 %v", dst)
	}
	mergeBankWords(dst, &WordBank{})
	if len(dst) != 1 {
		t.Fatalf("空词表不该加词，实际 %v", dst)
	}
}
