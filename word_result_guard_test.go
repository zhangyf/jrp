package main

import (
	"reflect"
	"testing"
)

func wr(n int, c bool) RecordResult { return RecordResult{Number: n, Correct: c} }

func ri(n int, blank, unknown, manual bool, answer string) ReviewItem {
	return ReviewItem{Number: n, Blank: blank, Unknown: unknown, Manual: manual, Answer: answer}
}

func TestFilterBlankWordResultsFailOpen(t *testing.T) {
	in := []RecordResult{wr(1, false), wr(2, true)}

	cases := []struct {
		name  string
		items []ReviewItem
	}{
		{"没有 review_items（Excel 回填）", nil},
		{"review_items 为空数组", []ReviewItem{}},
		{"题号对不上", []ReviewItem{ri(99, true, false, false, "")}},
		{"全是明确写过的行", []ReviewItem{ri(1, false, false, false, "答"), ri(2, false, false, false, "答")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := filterBlankWordResults(in, c.items)
			if !reflect.DeepEqual(got, in) {
				t.Fatalf("got %+v, want 原样 %+v", got, in)
			}
		})
	}

	if got := filterBlankWordResults(nil, []ReviewItem{ri(1, true, false, false, "")}); got != nil {
		t.Fatalf("空 results 应原样返回 nil，got %+v", got)
	}
}

func TestFilterBlankWordResultsKeepsUnknownAndManual(t *testing.T) {
	// 「不会」和「算对」的答案都是空的，绝不能被当成没写剔掉。
	items := []ReviewItem{
		ri(1, true, false, false, ""),  // 真正没写 → 剔
		ri(2, true, true, false, ""),   // 明确标了不会 → 放行
		ri(3, true, false, true, ""),   // 勾了算对 → 放行
		ri(4, true, false, false, "答"), // 填了没判 → 放行
		ri(5, false, false, false, ""), // blank=false → 放行
		ri(6, false, true, false, ""),  // 不会（blank 也 false）→ 放行
	}
	in := []RecordResult{
		wr(1, false), wr(2, false), wr(3, true),
		wr(4, false), wr(5, false), wr(6, false),
	}
	want := []RecordResult{
		wr(2, false), wr(3, true),
		wr(4, false), wr(5, false), wr(6, false),
	}
	got := filterBlankWordResults(in, items)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestFilterBlankWordResultsAccidentShape(t *testing.T) {
	// 复刻 2026-11-30 事故：228 题里 214 题空白、14 题真写了（13 对 1 错）。
	// 护栏后应只剩 14 题，且顺序、对错不变。
	var results []RecordResult
	var items []ReviewItem
	for n := 1; n <= 214; n++ {
		results = append(results, wr(n, false))
		items = append(items, ri(n, true, false, false, ""))
	}
	for n := 215; n <= 228; n++ {
		results = append(results, wr(n, n < 228))
		items = append(items, ri(n, false, false, false, "しりょう"))
	}
	got := filterBlankWordResults(results, items)
	if len(got) != 14 {
		t.Fatalf("剩 %d 题，want 14", len(got))
	}
	for i, r := range got {
		wantN := 215 + i
		if r.Number != wantN || r.Correct != (wantN < 228) {
			t.Fatalf("第 %d 项 = %+v，题号/对错被改了", i, r)
		}
	}
}

func TestFilterBlankWordResultsDuplicateNumberPrefersTouched(t *testing.T) {
	// 同一题号既有空白记录又有明确记录时，按「写过」放行，别误剔。
	items := []ReviewItem{
		ri(1, true, false, false, ""),
		ri(1, false, false, false, "答"),
	}
	in := []RecordResult{wr(1, true)}
	got := filterBlankWordResults(in, items)
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("got %+v, want 原样 %+v", got, in)
	}
}

func TestFilterBlankWordResultsAllBlank(t *testing.T) {
	items := []ReviewItem{ri(1, true, false, false, ""), ri(2, true, false, false, "")}
	got := filterBlankWordResults([]RecordResult{wr(1, false), wr(2, false)}, items)
	if len(got) != 0 {
		t.Fatalf("全空白应剔成空，got %+v", got)
	}
}
