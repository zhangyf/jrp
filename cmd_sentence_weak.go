// cmd_sentence_weak.go —— 弱词回炉待补清单（只读）
//
// 2026-11-30 老师定的口径：造句的锚点词不该只有「正确率≥80% + 闲置≥30 天」的熟词，
// 还要覆盖「上次答错 / 首次测试」的词。这批词在静态句库里没有变形句，
// 出题优先也挑不出来 —— 所以补句库是这套功能的前置条件。
//
// 本命令列出「档案里的弱词 - 句库已覆盖」的差集，并按现有
// PickPrototypes 的打分给出课本原型句骨架，供离线批量生成变形句后用
// `sentence-review-bank --merge` 补批。纯只读，不写任何 COS 对象。
//
//	jrp --lang ja sentence-review-weak [--limit N] [--protos N]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/zhangyf/jrp/internal/archive"
	"github.com/zhangyf/jrp/internal/sentence"
	"github.com/zhangyf/jrp/internal/words"
)

func runSentenceReviewWeak(fs *flag.FlagSet, lang string) {
	limit := fs.Int("limit", 50, "最多列出多少个待补弱词（0 = 全部）")
	nproto := fs.Int("protos", 3, "每个词推荐几条原型句骨架")
	_ = fs.Parse(cmdArgs)

	storage, err := NewStorage(lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()

	rb, err := storage.DownloadReviewBank(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: 读取回炉句库失败：%v\n", err)
		os.Exit(1)
	}
	covered := map[string]bool{}
	for _, s := range rb.Sentences {
		if s.Word != "" {
			covered[s.Word] = true
		}
	}

	bank, err := storage.DownloadSentenceBank(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: 读取主句库失败：%v\n", err)
		os.Exit(1)
	}
	byLesson := sentence.GroupProtosByLesson(bank.Sentences)

	data, _, err := storage.DownloadLatestArchive(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: 读取档案失败：%v\n", err)
		os.Exit(1)
	}
	arc, err := archive.ParseArchive(string(data), lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: 解析档案失败：%v\n", err)
		os.Exit(1)
	}
	meta, _ := storage.DownloadWordMeta(ctx) // 读不到就留空，不致命

	type item struct {
		Word       string                  `json:"word"`
		Def        string                  `json:"def"`
		Pos        string                  `json:"pos"`
		Lesson     string                  `json:"lesson"`
		Status     string                  `json:"status"`
		Reviews    int                     `json:"reviews"`
		Errors     int                     `json:"errors"`
		ConsecOK   int                     `json:"consecutive_correct"`
		LastReview string                  `json:"last_review"`
		Protos     []sentence.ProtoSuggest `json:"prototypes,omitempty"`
	}

	weak := sentence.WeakWords(arc)
	var missing []item
	totalWeak, coveredCount := 0, 0
	seen := map[string]bool{}
	for _, g := range arc.Groups {
		for _, w := range g.Words {
			if w.Word == "" || seen[w.Word] || !weak[w.Word] {
				continue
			}
			seen[w.Word] = true
			totalWeak++
			if covered[w.Word] {
				coveredCount++
				continue
			}
			pos, _, _, _ := words.LookupWordMeta(meta, w.Word)
			ln := sentence.GroupLesson(w.Group)
			missing = append(missing, item{
				Word: w.Word, Def: w.Definition, Pos: pos,
				Lesson: sentence.LessonLabel(ln), Status: w.Status,
				Reviews: w.ReviewCount, Errors: w.ErrorCount,
				ConsecOK: w.ConsecutiveCorrect, LastReview: w.LastReview,
				Protos: sentence.ProtoList(sentence.PickPrototypes(byLesson, ln, *nproto, pos)),
			})
		}
	}

	// 错得多的、练得多的排前面：最该进句子的先补。
	sort.SliceStable(missing, func(i, j int) bool {
		if missing[i].Errors != missing[j].Errors {
			return missing[i].Errors > missing[j].Errors
		}
		if missing[i].Reviews != missing[j].Reviews {
			return missing[i].Reviews > missing[j].Reviews
		}
		return missing[i].Word < missing[j].Word
	})
	total := len(missing)
	if *limit > 0 && len(missing) > *limit {
		missing = missing[:*limit]
	}

	outputResult(map[string]interface{}{
		"success":  true,
		"command":  "sentence-review-weak",
		"language": lang,
		"note":     "只读体检，未写入任何数据。判据：ConsecutiveCorrect==0（上次错，含新词）或 Status 含待测试。",
		"criteria": map[string]interface{}{
			"weak":    "ConsecutiveCorrect==0 || 待测试",
			"exclude": "回炉句库里已有该词的变形句",
		},
		"summary": map[string]interface{}{
			"weak_words":      totalWeak,
			"already_covered": coveredCount,
			"missing":         total,
			"shown":           len(missing),
			"bank_sentences":  len(rb.Sentences),
			"bank_covered":    len(covered),
			"weak_quota":      "由 plan-config 的 sentence_review_weak_quota 控制，0=关掉",
		},
		"next_step": "按 prototypes 生成变形句（课本原型句只换一个词、助词不动），存成裸数组 JSON，用 sentence-review-bank --merge <file> 补批",
		"words":     missing,
	})
}
