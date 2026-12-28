package words

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// 备注里「拿答案做备注」的入口校验。
//
// 口径是 2026-12-01 老师定的那条：**尽量避免用答案来做备注** ——
// 不是把日语翻译成中文，而是删掉拿目标词做例句、做同音辨析、给固定搭配的分句。
// 当时只清了存量；2026-12-28 又在第31课新词里撞见「きちんと食べる」
// 「気持ち悪い」两条，所以把判据固化成纯函数，挂在所有写释义的入口上。
//
// 判据（跟清存量时用的脚本一致）：
//   - 备注 = definition 首个「（」或「(」之后的内容；
//   - 按 ；;：:／ 切成分句；
//   - 某分句同时满足 ① 含日语假名 ② 含本词词干 ⇒ 判泄露。
//
// 纯中文分句一律保留；「含别的同音词、但不含本词词干」的分句也保留
// （12-01 明确说过的口径：约 150 条这样的括号不动，它们不泄露本词答案）。
//
// 只做检测、点名告警，不改写、不阻断 —— 跟 SameDefinitionWords 的
// 「不阻断，只点名」同一套规矩。自动改写会切坏嵌套括号，清存量时踩过。
var (
	noteKanaRe     = regexp.MustCompile(`[\p{Hiragana}\p{Katakana}]`)
	noteHanBlockRe = regexp.MustCompile(`\p{Han}{2,}`)
	noteHanHiraRe  = regexp.MustCompile(`\p{Han}\p{Hiragana}{1,3}`)
	noteClauseRe   = regexp.MustCompile(`[；;：:／]`)
	noteDefRe      = regexp.MustCompile(`[（(]`)
)

// NoteLeakClauses 返回 definition 的括号备注里把本词答案带出来的分句；没有泄露返回 nil。
func NoteLeakClauses(word, def string) []string {
	i := noteDefRe.FindStringIndex(def)
	if i == nil || i[0] == 0 {
		return nil
	}
	note := strings.TrimSpace(def[i[1]:])
	note = strings.TrimRight(note, "）) ")
	return NoteLeakInNote(word, note)
}

// NoteLeakInNote 对一段独立备注文本（word_meta.json 的 note）判泄露。
// word-note 入口直接调这个；definition 的括号走 NoteLeakClauses。
func NoteLeakInNote(word, note string) []string {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil
	}
	kana, kanji, _ := SplitLexiconWord(word)
	stems := noteStems(kana, kanji)
	if len(stems) == 0 {
		return nil
	}
	var out []string
	for _, c := range noteClauseRe.Split(note, -1) {
		c = strings.TrimSpace(c)
		if c == "" || !noteKanaRe.MatchString(c) {
			continue
		}
		for _, st := range stems {
			if strings.Contains(c, st) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// noteStems 造本词的各种词干：完整假名 / 完整汉字写法 / 汉字块 /
// 汉字+送りがな / ます形词干。覆盖「きちんと食べる」「故障する」「うまく説明した」
// 这类活用形，同时不把纯中文分句误判进来。
func noteStems(kana, kanji string) []string {
	set := map[string]bool{}
	add := func(s string) {
		if utf8.RuneCountInString(s) >= 2 {
			set[s] = true
		}
	}
	add(kana)
	add(kanji)
	for _, m := range noteHanBlockRe.FindAllString(kanji, -1) {
		add(m)
	}
	for _, m := range noteHanHiraRe.FindAllString(kanji, -1) {
		add(m)
	}
	add(strings.TrimSpace(strings.NewReplacer("～", "", "~", "", "(", "", ")", "", "（", "", "）", "").Replace(kanji)))
	// ます形动词：まとめます → まとめ（まとめる）、おします → おし（押します）
	if strings.HasSuffix(kana, "ます") {
		add(strings.TrimSuffix(kana, "ます"))
	}
	// い形容词/副词：うまい → うま（うまく）
	if r := []rune(kana); len(r) >= 3 {
		add(string(r[:len(r)-1]))
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	return out
}
