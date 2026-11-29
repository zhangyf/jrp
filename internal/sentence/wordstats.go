package sentence

// 造句词账：把「这个词放进句子里还调不调得出来」单独记一份流水。
//
// 三条口径（2026-11-29 老师定）：
//  1. 档案（7 列）一个字节不动，正确率公式、间隔重复、钉子户全不碰。
//  2. 只有回炉变形句（句库里带 Word 锚点词）才记；课本原文默写无锚点，
//     整句对错都不进词账。
//  3. 只记锚点词的成败：整句判错但锚点词用对了（非锚点词错 / 句式错），
//     这一句不进词账，只记一个观察值 OtherError，绝不拿别人的错惩罚目标词。
//
// 判错的句子才需要 TargetUsed（判句接口算好、前端随 sentence_results 带回）；
// 判对的句子整句都对，锚点词必然用对，服务端直接记。nil 表示没有归因信息
// —— 判错时宁可整句跳过，也绝不靠猜往词账里写。

import (
	"regexp"
	"strings"
)

// WordStats 一个词在句子里的表现。跟档案的 ReviewCount/ErrorCount 互不换算，
// 也不参与正确率公式。
type WordStats struct {
	Total      int    `json:"total"`       // 锚点句考过几次
	Correct    int    `json:"correct"`     // 整句判对
	Wrong      int    `json:"wrong"`       // 整句判错且锚点词没用对
	OtherError int    `json:"other_error"` // 整句判错但锚点词用对（不进词账）
	LastSeen   string `json:"last_seen"`
	LastWrong  string `json:"last_wrong"`
}

// SentenceWordStats 整份词账，按用户隔离（personalBase）。
type SentenceWordStats struct {
	Version int                   `json:"version"`
	Updated string                `json:"updated"`
	Words   map[string]*WordStats `json:"words"`
}

// NewSentenceWordStats 空账本。
func NewSentenceWordStats() *SentenceWordStats {
	return &SentenceWordStats{Words: map[string]*WordStats{}}
}

// AnchorWord 按参考答案原文反查回炉句库的锚点词。
// 查不到 = 课本原文默写（无锚点），返回空串 —— 两类句子天然分开，
// 不需要额外给题目加 type 字段，出题数据结构也不用动。
func AnchorWord(answer string, bank *ReviewBank) string {
	if bank == nil {
		return ""
	}
	n := Norm(answer)
	if n == "" {
		return ""
	}
	for i := range bank.Sentences {
		if Norm(bank.Sentences[i].Answer) == n {
			return strings.TrimSpace(bank.Sentences[i].Word)
		}
	}
	return ""
}

var hiraganaRe = regexp.MustCompile(`\p{Hiragana}`)

// 去掉这些词尾后剩下的部分当词干。顺序不能乱：长的必须先试，
// 否则「ました」会先被「た」切一刀，词干就短了。
var kanaSuffixes = []string{
	"ました", "ません", "でした", "かった", "くて", "ます", "です", "ない",
	"た", "て", "い", "く", "な",
}

// wordStems 从档案词形「かな(漢字)」抽出可用于局部匹配的词干。
// 汉字写法去掉尾部送り仮名（買います → 買，学生写 買って 也能命中）；
// 假名写法去掉常见活用词尾（かいます → かい，学生写 かいました 也能命中）。
// ⚠️ 这是有限规则，不是日语形态学分析：只求「这个词有没有出现」，不求变形成不成立。
func wordStems(word string) []string {
	w := strings.TrimSpace(word)
	if w == "" {
		return nil
	}
	// 词形约定：半角括号 = 汉字写法，全角括号 = 语法注释。
	// 注释不是词的一部分，先剥掉，否则假名词干里会混进「（名詞）」这类文字，
	// 导致整句明明写了这个词却匹配不上。
	if i := strings.Index(w, "（"); i >= 0 {
		if j := strings.LastIndex(w, "）"); j > i {
			// ⚠️ 全角「）」是 3 字节，Index 给的是字节偏移，必须跳 len("）")，
			// 写 j+1 会留下半个 UTF-8 字符，词干尾部混进 RuneError 就永远匹配不上。
			w = strings.TrimSpace(w[:i] + w[j+len("）"):])
		}
	}
	kana, kanji := w, ""
	if i := strings.Index(w, "("); i >= 0 && strings.HasSuffix(w, ")") {
		kana = strings.TrimSpace(w[:i])
		kanji = strings.TrimSpace(w[i+1 : len(w)-1])
	}
	var out []string
	if kanji != "" {
		r := []rune(kanji)
		end := len(r)
		for end > 0 && hiraganaRe.MatchString(string(r[end-1])) {
			end--
		}
		if end > 0 {
			out = append(out, string(r[:end]))
		}
	}
	k := []rune(kana)
	for _, suf := range kanaSuffixes {
		s := []rune(suf)
		if len(k) > len(s) && string(k[len(k)-len(s):]) == suf {
			k = k[:len(k)-len(s)]
			break
		}
	}
	if len(k) >= 2 {
		out = append(out, string(k))
	}
	return out
}

// TargetUsed 判断学生写的句子里锚点词有没有被用上（认汉字/假名/活用词干）。
// ⚠️ 局部确定性判断，不调模型：长期流水不能被模型的随机误判污染。
func TargetUsed(word, input string) bool {
	n := Norm(input)
	if n == "" {
		return false
	}
	for _, s := range wordStems(word) {
		if s != "" && strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// ApplySentenceWordStats 把一批造句结果记进词账。
// 只处理「有锚点 + 有归因信息」的句子；其余一律跳过，绝不猜。
func ApplySentenceWordStats(stats *SentenceWordStats, results []SentenceResult,
	bank *ReviewBank, date string) *SentenceWordStats {
	if stats == nil {
		stats = NewSentenceWordStats()
	}
	if stats.Words == nil {
		stats.Words = map[string]*WordStats{}
	}
	for _, r := range results {
		word := AnchorWord(r.Answer, bank)
		if word == "" {
			continue // 课本原文默写，无锚点
		}
		// ⚠️ 整句判对时不需要前端归因：字面一致的句子前端压根不调判句接口
		// （web/sentence.js 的 grade() 直接判对），TargetUsed 必然是 nil。
		// 若这里也要求归因，判对的锚点句会全部漏记，流水就只剩错句了。
		if r.Correct {
			w := ensureWord(stats, word)
			w.LastSeen = date
			w.Total++
			w.Correct++
			continue
		}
		if r.TargetUsed == nil {
			continue // 判错但没归因信息（模型挂了 / 老前端）：跳过，绝不猜
		}
		w := ensureWord(stats, word)
		w.LastSeen = date
		if !*r.TargetUsed {
			w.Total++
			w.Wrong++
			w.LastWrong = date
		} else {
			// 非锚点词错 / 句式错：不进词账，只留观察值
			w.OtherError++
		}
	}
	stats.Updated = date
	return stats
}

func ensureWord(stats *SentenceWordStats, word string) *WordStats {
	w := stats.Words[word]
	if w == nil {
		w = &WordStats{}
		stats.Words[word] = w
	}
	return w
}
