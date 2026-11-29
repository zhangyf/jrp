package sentence

import "testing"

func statsBank() *ReviewBank {
	return &ReviewBank{Sentences: []ReviewSentence{
		{ID: "R1", Word: "かいます(買います)", Answer: "森さんは 今日 買いました。"},
		{ID: "R2", Word: "としょかん(図書館)", Answer: "図書館へ 行きます。"},
		{ID: "R3", Word: "ひろい", Answer: "この部屋は 広いです。"},
	}}
}

func bptr(b bool) *bool { return &b }

func TestAnchorWord(t *testing.T) {
	cases := []struct {
		name, answer, want string
		bank               *ReviewBank
	}{
		{"回炉句", "森さんは 今日 買いました。", "かいます(買います)", statsBank()},
		{"归一化后仍能命中", "森さんは今日買いました", "かいます(買います)", statsBank()},
		{"课本原文无锚点", "小野さんは 歌が 好きです。", "", statsBank()},
		{"句库为空", "森さんは 今日 買いました。", "", &ReviewBank{}},
		{"句库读不到", "森さんは 今日 買いました。", "", nil},
		{"空答案", "   。 ", "", statsBank()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := AnchorWord(c.answer, c.bank); got != c.want {
				t.Fatalf("AnchorWord = %q, want %q", got, c.want)
			}
		})
	}
}

func TestTargetUsedRecognizesInflection(t *testing.T) {
	cases := []struct {
		name, word, input string
		want              bool
	}{
		{"汉字写法", "かいます(買います)", "本を買いました。", true},
		{"汉字另一种活用", "かいます(買います)", "本を買ってください", true},
		{"假名写法", "かいます(買います)", "ほんをかいました", true},
		{"完全没写这个词", "かいます(買います)", "本を読みました", false},
		{"汉字名词", "としょかん(図書館)", "図書館へ行きます", true},
		{"假名名词", "としょかん(図書館)", "としょかんへ いきます", true},
		{"全角括号是语法注释", "としょかん（名詞）", "としょかんへ いきます", true},
		{"い形容词", "ひろい", "このへやはひろいです", true},
		{"い形容词换词", "ひろい", "このへやはせまいです", false},
		{"空答案", "ひろい", "", false},
		{"空词形", "", "このへやはひろいです", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := TargetUsed(c.word, c.input); got != c.want {
				t.Fatalf("TargetUsed(%q, %q) = %v, want %v", c.word, c.input, got, c.want)
			}
		})
	}
}

func TestApplySentenceWordStats(t *testing.T) {
	bank := statsBank()
	in := []SentenceResult{
		{Number: 1, Correct: true, Answer: "森さんは 今日 買いました。", TargetUsed: bptr(true)},
		{Number: 2, Correct: false, Answer: "森さんは 今日 買いました。", TargetUsed: bptr(false)},
		{Number: 3, Correct: false, Answer: "森さんは 今日 買いました。", TargetUsed: bptr(true)}, // 句式错，不进词账
		{Number: 4, Correct: true, Answer: "図書館へ 行きます。", TargetUsed: bptr(true)},
		{Number: 5, Correct: false, Answer: "小野さんは 歌が 好きです。", TargetUsed: bptr(false)}, // 课本原文，无锚点
		{Number: 6, Correct: false, Answer: "森さんは 今日 買いました。", TargetUsed: nil},         // 老前端，无归因
	}
	got := ApplySentenceWordStats(nil, in, bank, "2026-11-29")

	if got.Updated != "2026-11-29" {
		t.Fatalf("Updated = %q", got.Updated)
	}
	if len(got.Words) != 2 {
		t.Fatalf("words = %d, want 2 (课本原文不该进账)", len(got.Words))
	}
	buy := got.Words["かいます(買います)"]
	if buy == nil {
		t.Fatal("锚点词 かいます 没记账")
	}
	if buy.Total != 2 || buy.Correct != 1 || buy.Wrong != 1 || buy.OtherError != 1 {
		t.Fatalf("かいます = %+v, want Total2 Correct1 Wrong1 OtherError1", *buy)
	}
	if buy.LastSeen != "2026-11-29" || buy.LastWrong != "2026-11-29" {
		t.Fatalf("日期 = %+v", *buy)
	}
	lib := got.Words["としょかん(図書館)"]
	if lib == nil || lib.Total != 1 || lib.Correct != 1 || lib.Wrong != 0 {
		t.Fatalf("としょかん = %+v", lib)
	}
}

func TestApplySentenceWordStatsSkipsWithoutAttribution(t *testing.T) {
	in := []SentenceResult{
		{Correct: false, Answer: "森さんは 今日 買いました。", TargetUsed: nil},
	}
	got := ApplySentenceWordStats(nil, in, statsBank(), "2026-11-29")
	if len(got.Words) != 0 {
		t.Fatalf("老前端没有归因信息时不该记任何词，got %+v", got.Words)
	}
}

func TestApplySentenceWordStatsCorrectNeedsNoAttribution(t *testing.T) {
	// 网页端字面判对的句子不调判句接口，TargetUsed 必然是 nil。
	// 这类句子必须照样记「锚点词用对」，否则流水只剩错句。
	in := []SentenceResult{
		{Correct: true, Answer: "森さんは 今日 買いました。", TargetUsed: nil},
	}
	got := ApplySentenceWordStats(nil, in, statsBank(), "2026-11-29")
	w := got.Words["かいます(買います)"]
	if w == nil || w.Total != 1 || w.Correct != 1 || w.Wrong != 0 {
		t.Fatalf("判对句不该要求归因信息，got %+v", w)
	}
}

func TestApplySentenceWordStatsAccumulates(t *testing.T) {
	bank := statsBank()
	r := []SentenceResult{
		{Correct: false, Answer: "森さんは 今日 買いました。", TargetUsed: bptr(false)},
	}
	got := ApplySentenceWordStats(nil, r, bank, "2026-11-29")
	got = ApplySentenceWordStats(got, r, bank, "2026-11-30")
	w := got.Words["かいます(買います)"]
	if w == nil || w.Total != 2 || w.Wrong != 2 || w.LastWrong != "2026-11-30" {
		t.Fatalf("累加结果 = %+v", w)
	}
}
