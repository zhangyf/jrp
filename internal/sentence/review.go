package sentence

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zhangyf/jrp/internal/archive"
	"github.com/zhangyf/jrp/internal/review"
)

// 回炉变形句：把「正确率不错、但很久没见面」的词塞回课本句型里再练一遍。
//
// 背景（2026-10-09 老师提的）：档案里有一大批正确率≥80%、但 30 天以上没复习的词。
// 按艾宾浩斯间隔它们还没到期，可实际已经忘得差不多了。直接加进单词复习等于
// 「又背一遍词表」——老师明确不要。所以走造句：拿句库里的原型句，只换掉一个词，
// 助词序列一个字不动，写整句时自然要把那个词写出来。
//
// 为什么不从课本原文里找含该词的句子：实测 290 个回炉词只有 58% 能在课本句子里
// 找到，没命中的全是カナダ / ピザ / アニメ / まんが 这类生词表名词——标日初级
// 前 17 课课文里压根没出现过。变形句不看运气，覆盖率 100%。
//
// 句库由 AI 生成（词性匹配、语义合理性由人/AI 把关），Go 只负责挑，不做任何
// 换词拼接——Go 里没有分词器，判断不出句子里哪个位置能换什么词性。

// DefaultReviewIdleDays 一个词闲置多少天以上才算「回炉」。
const DefaultReviewIdleDays = 30

// CircleRank 圆级分档，数字小的先出：三圆 0、二圆 1、一圆 2、没标 3。
//
// ⚠️ 只认 word_meta 里存的这三个中文值 —— 手册就是这么标的手写分级，
// 写成别的（"3圆"/"三星"）一律落「没标」档，不参与优先。
func CircleRank(circle map[string]string, word string) int {
	switch circle[word] {
	case "三圆":
		return 0
	case "二圆":
		return 1
	case "一圆":
		return 2
	}
	return 3
}

// WordIdleDays 算某个词距上次复习过了多少天。
//
// 档案里 LastReview 只有 MM/DD，没有年份。规则：不晚于今天就算今年，
// 晚于今天（比如今天是 10/09、值是 12/25）就算去年 —— 跨年只可能往回推一年。
// 解析不出来返回 -1，调用方按「不限制」处理，宁可多练不要漏。
func WordIdleDays(w review.Word, today time.Time) int {
	parts := strings.Split(strings.TrimSpace(w.LastReview), "/")
	if len(parts) != 2 {
		return -1
	}
	mm, err1 := strconv.Atoi(parts[0])
	dd, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || mm < 1 || mm > 12 || dd < 1 || dd > 31 {
		return -1
	}
	year := today.Year()
	curMM, curDD := int(today.Month()), today.Day()
	if mm > curMM || (mm == curMM && dd > curDD) {
		year--
	}
	d := time.Date(year, time.Month(mm), dd, 0, 0, 0, 0, today.Location())
	if d.After(today) {
		return -1
	}
	return int(today.Sub(d).Hours() / 24)
}

// wordIdleMap 把档案摊成「完整词形 -> 闲置天数」，供挑句时过滤。
func wordIdleMap(arc *archive.Archive, today time.Time) map[string]int {
	out := map[string]int{}
	if arc == nil {
		return out
	}
	for _, g := range arc.Groups {
		for _, w := range g.Words {
			if w.Word == "" {
				continue
			}
			if d := WordIdleDays(w, today); d >= 0 {
				out[w.Word] = d
			}
		}
	}
	return out
}

// BuildReviewSentences 挑 n 条回炉句。纯函数，不碰 COS。
//
// 三条筛选，顺序不能反：
//  1. exclude —— 去掉当天已经出过的（原句轮转或错句重练里已包含）
//  2. 闲置过滤 —— 锚点词最近刚复习过（< minIdleDays）就跳过。句库是静态的，
//     不刷这一层的话，练过的词会一直占着名额，回炉就退化成随机抽句
//  3. 「最久没出过」排序 —— 池子比每天的名额大得多（290 词 vs 12 句），
//     不排序永远轮不到后半截
//  4. 同一原型句当天只用一次 —— 原型句当天被选中过就跳过它的变形句，
//     且多个回炉词共用一个骨架时也只留一条。否则会出现第 20 句写
//     「森さんは 先週 休みました」、第 22 句写「森さんは 今日 休みました」，
//     骨架刚练过一遍，变形句等于白出。
//  5. 圆级分层（2026-11-03）：三圆词（手册最高频）拿 circleRatio% 的名额，
//     剩下的名额给二圆 / 一圆 / 没标。层内仍按第 3 步的「最久没出过」排。
//     三圆池子不够就由其他档补满 —— 是「占大头」不是「独占」，题量永不缩水。
//     circle 为 nil（读不到 word_meta）或 circleRatio <= 0 时整步跳过，
//     行为跟没加这个功能时一模一样。
//
// arc 传 nil 时跳过第 2 步（拿不到档案就当全都回炉，宁可多练）。
func BuildReviewSentences(bank *ReviewBank, hist SentenceHistory, arc *archive.Archive,
	today time.Time, n int, exclude map[string]bool, minIdleDays int,
	circle map[string]string, circleRatio int) []BankSentence {
	return buildReviewSentences(bank, hist, arc, today, n, exclude, minIdleDays,
		circle, circleRatio, nil, 0)
}

// BuildReviewSentencesWithWeak 在原有挑句规则上叠加「弱词优先」（2026-11-30）。
//
// 背景：回炉句库原本只收「正确率≥80% + 闲置≥30 天」的熟词，练的全是已经会用的词。
// 老师要的是「之前写错的 / 首次测试的词」也能进造句。这批词刚复习过，闲置不足 30 天，
// 会被原来的闲置过滤直接挡掉 —— 所以补了句库还不够，必须同时豁免过滤并优先挑。
//
// weak 由 WeakWords(arc) 算出；weakQuota 是弱词句的名额上限（<=0 或 weak 为空 =
// 完全走原规则，逐字等价）。题量 n 不变、课本原文不动、档案一个字节不动。
func BuildReviewSentencesWithWeak(bank *ReviewBank, hist SentenceHistory, arc *archive.Archive,
	today time.Time, n int, exclude map[string]bool, minIdleDays int,
	circle map[string]string, circleRatio int,
	weak map[string]bool, weakQuota int) []BankSentence {
	return buildReviewSentences(bank, hist, arc, today, n, exclude, minIdleDays,
		circle, circleRatio, weak, weakQuota)
}

// WeakWords 从档案算出「上次答错 / 还没测过」的词形集合。
//
// 判据（2026-11-29 定稿口径）：ConsecutiveCorrect == 0（上次错，含 ReviewCount=0 的新词）
// 或 Status 含「待测试」。用「已落库状态」而非「今天写错了什么」，一批题生成后锁定，
// 今天错的词影响明天的题。arc 为 nil 返回 nil（调用方按「没有弱词」处理，fail-open）。
func WeakWords(arc *archive.Archive) map[string]bool {
	if arc == nil {
		return nil
	}
	out := map[string]bool{}
	for _, g := range arc.Groups {
		for _, w := range g.Words {
			if w.Word == "" {
				continue
			}
			if w.ConsecutiveCorrect == 0 || strings.Contains(w.Status, "待测试") {
				out[w.Word] = true
			}
		}
	}
	return out
}

func buildReviewSentences(bank *ReviewBank, hist SentenceHistory, arc *archive.Archive,
	today time.Time, n int, exclude map[string]bool, minIdleDays int,
	circle map[string]string, circleRatio int,
	weak map[string]bool, weakQuota int) []BankSentence {

	// ⚠️ 回滚开关：quota<=0 时连「弱词豁免闲置过滤」也一起关掉，
	// 否则 plan-config 设 0 仍会放进刚复习过的词，回不到改造前的编排。
	if weakQuota <= 0 {
		weak = nil
	}

	if bank == nil || n <= 0 {
		return nil
	}

	idle := wordIdleMap(arc, today)

	// 每句上次出过的时间（复用 sentence_history，跟原句共用同一套去重账本）。
	lastSeen := make(map[string]time.Time)
	for dateStr, answers := range hist {
		d, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			continue
		}
		for _, a := range answers {
			k := Norm(a)
			if k == "" {
				continue
			}
			if cur, ok := lastSeen[k]; !ok || d.After(cur) {
				lastSeen[k] = d
			}
		}
	}

	type cand struct {
		s    ReviewSentence
		last time.Time // 零值 = 从没出过
	}
	var cs []cand
	for _, s := range bank.Sentences {
		if s.Answer == "" {
			continue
		}
		k := Norm(s.Answer)
		if k == "" || exclude[k] {
			continue
		}
		// 原型句当天已经出过（作为原句或别的变形句）→ 跳过
		if s.Prototype != "" && exclude[Norm(s.Prototype)] {
			continue
		}
		// ⚠️ 弱词豁免闲置过滤：上次错 / 待测试的词往往刚复习过（闲置 < 30 天），
		// 不豁免的话就算给它们补了句子也永远挑不出来。weak 为 nil 时行为逐字不变。
		if minIdleDays > 0 && s.Word != "" && !weak[s.Word] {
			if d, ok := idle[s.Word]; ok && d >= 0 && d < minIdleDays {
				continue
			}
		}
		cs = append(cs, cand{s: s, last: lastSeen[k]})
	}

	// 从没出过优先，其次最久没出过，最后按 id 稳定（跟 sortCands 同一套语义）。
	sort.SliceStable(cs, func(i, j int) bool {
		zi, zj := cs[i].last.IsZero(), cs[j].last.IsZero()
		if zi != zj {
			return zi
		}
		if !zi && !cs[i].last.Equal(cs[j].last) {
			return cs[i].last.Before(cs[j].last)
		}
		return cs[i].s.ID < cs[j].s.ID
	})

	out := make([]BankSentence, 0, n)
	usedProto := make(map[string]bool)
	// take 最多再往 out 里加 quota 条，总数永不超过 n。
	// 同一骨架当天只留一条（usedProto 跨层共享，分层也不能破这条）。
	// ⚠️ quota 是「本次最多加几条」：弱词先占掉几个名额后，圆级分层仍按自己的
	// 比例加，不会被整体上限提前掐断。原来「out 到 limit 就停」在 out 从 0
	// 开始时与之等价，所以 weakQuota=0 的路径行为逐字不变。
	take := func(list []cand, quota int) {
		added := 0
		for _, c := range list {
			if len(out) >= n || added >= quota {
				return
			}
			if c.s.Prototype != "" {
				pk := Norm(c.s.Prototype)
				if usedProto[pk] {
					continue
				}
				usedProto[pk] = true
			}
			out = append(out, BankSentence{
				ID:        c.s.ID,
				Lesson:    c.s.Lesson,
				Type:      "transformed",
				Prototype: c.s.Prototype,
				Answer:    c.s.Answer,
				Chinese:   c.s.Chinese,
				Note:      c.s.Note,
			})
			added++
		}
	}

	// 弱词优先：先从「上次错 / 待测试」的锚点句里取最多 weakQuota 条。
	// 剩余名额照旧走圆级分层，题量 n 不变；没取完的弱词最后兜底补满。
	rest := cs
	var weakLeft []cand
	if weakQuota > 0 && len(weak) > 0 {
		var weakCands, others []cand
		for _, c := range cs {
			if weak[c.s.Word] {
				weakCands = append(weakCands, c)
			} else {
				others = append(others, c)
			}
		}
		quota := weakQuota
		if quota > n {
			quota = n
		}
		take(weakCands, quota)
		rest = others
		weakLeft = weakCands
	}

	// 圆级分层：三圆一组，其余一组，组内保持上面排好的顺序。
	// 三圆名额是上限不是保底 —— 不够时剩下的名额由其他档吃掉。
	if circleRatio > 0 && circle != nil {
		var three, otherCands []cand
		for _, c := range rest {
			if CircleRank(circle, c.s.Word) == 0 {
				three = append(three, c)
			} else {
				otherCands = append(otherCands, c)
			}
		}
		take(three, n*circleRatio/100)
		take(otherCands, n)
		take(three, n)
	} else {
		take(rest, n)
	}
	// 弱词还有剩、名额也没满 → 补上（已取过的会被 usedProto 跳过）
	if len(out) < n && len(weakLeft) > 0 {
		take(weakLeft, n)
	}
	return out
}
