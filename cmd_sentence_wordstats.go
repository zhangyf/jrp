// cmd_sentence_wordstats.go —— 造句词账只读体检
//
// 造句词账（plans/sentence_word_stats.json）平时是后台流水，写进去没人看得见等于没做。
// 这个命令是最小可见出口：只读、不写 COS、不改档案、不碰线上，本地 CLI 就能扫一眼
// 「哪些词放进句子里调不出来」，并跟档案里的状态 / 正确率并列对照。
//
//	jrp --lang ja sentence-word-stats [--top N]
//
// ⚠️ 档案读不到时 status / accuracy 留空，词账照常输出 —— 并列展示是锦上添花，
// 绝不能因为档案一时读不到就把整个体检弄挂。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/zhangyf/jrp/internal/archive"
	"github.com/zhangyf/jrp/internal/sentence"
)

func runSentenceWordStats(fs *flag.FlagSet, lang string) {
	top := fs.Int("top", 30, "只列前 N 个词（按锚点词没调出的次数降序），0 = 全列")
	_ = fs.Parse(cmdArgs)
	if *top < 0 {
		*top = 30
	}

	storage, err := NewStorage(lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()

	ws, err := storage.DownloadSentenceWordStats(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: 读取造句词账失败：%v\n", err)
		os.Exit(1)
	}
	if ws == nil {
		ws = sentence.NewSentenceWordStats()
	}

	// 档案只用来并列显示，读不到不影响词账本身。
	arch := map[string]struct {
		status   string
		accuracy float64
	}{}
	if data, _, derr := storage.DownloadLatestArchive(ctx); derr == nil {
		if a, perr := archive.ParseArchive(string(data), lang); perr == nil {
			for _, g := range a.Groups {
				for _, w := range g.Words {
					if w.Word == "" {
						continue
					}
					acc := 0.0
					if w.ReviewCount > 0 {
						acc = float64(w.ReviewCount-w.ErrorCount) / float64(w.ReviewCount)
					}
					arch[w.Word] = struct {
						status   string
						accuracy float64
					}{w.Status, sentence.RoundAcc(acc)}
				}
			}
		}
	}

	type row struct {
		Word            string  `json:"word"`
		ArchiveStatus   string  `json:"archive_status,omitempty"`
		ArchiveAccuracy float64 `json:"archive_accuracy,omitempty"`
		Total           int     `json:"sentence_total"`
		Correct         int     `json:"sentence_correct"`
		Wrong           int     `json:"target_missed"`
		OtherError      int     `json:"other_error"`
		LastWrong       string  `json:"last_wrong,omitempty"`
	}
	rows := make([]row, 0, len(ws.Words))
	var total, correct, wrong, other int
	for word, w := range ws.Words {
		if w == nil {
			continue
		}
		r := row{
			Word: word, Total: w.Total, Correct: w.Correct,
			Wrong: w.Wrong, OtherError: w.OtherError, LastWrong: w.LastWrong,
		}
		if a, ok := arch[word]; ok {
			r.ArchiveStatus = a.status
			r.ArchiveAccuracy = a.accuracy
		}
		rows = append(rows, r)
		total += w.Total
		correct += w.Correct
		wrong += w.Wrong
		other += w.OtherError
	}
	// 最该补的词排最前面：锚点没调出多的 → 考得多的 → 词形稳定排序。
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Wrong != rows[j].Wrong {
			return rows[i].Wrong > rows[j].Wrong
		}
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].Word < rows[j].Word
	})
	shown := rows
	if *top > 0 && len(shown) > *top {
		shown = shown[:*top]
	}

	pct := func(n, d int) float64 {
		if d == 0 {
			return 0
		}
		return sentence.RoundAcc(float64(n) / float64(d) * 100)
	}
	outputResult(map[string]interface{}{
		"success":  true,
		"command":  "sentence-word-stats",
		"language": lang,
		"note": "只读体检，未写入任何数据。sentence_correct = 整句判对；target_missed = 判错且锚点词没用上" +
			"（唯一进词账的错误）；other_error = 判错但锚点词用对（句式/别的词错，只记观察值，不进词账）。" +
			"archive_* 是词档案现状，跟造句词账互不影响。",
		"summary": map[string]interface{}{
			"words":               len(rows),
			"shown":               len(shown),
			"sentence_total":      total,
			"sentence_correct":    correct,
			"target_missed":       wrong,
			"other_error":         other,
			"sentence_accuracy_p": pct(correct, total),
			"target_hit_rate_p":   pct(total-wrong, total),
			"updated":             ws.Updated,
		},
		"words": shown,
	})
}
