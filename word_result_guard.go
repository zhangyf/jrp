// word_result_guard.go —— /api/record 单词分支的防呆护栏
//
// 2026-11-30 事故：鸿蒙微信小程序的 grade() 给整屏每一行都标了 graded（含空白行），
// doSubmit() 又拿 graded 当提交名单，结果 228 题里 214 题没写，全被当成答错写进档案
// （累计答错 +215、钉子户 +26、当天 plan 被剪空）。小程序端已修，但旧客户端、
// 草稿恢复、以后新加的入口都可能再犯 —— 服务端最后再兜一道。
//
// ⚠️ 剔除条件必须四个同时成立，少一个都会误伤：
//
//	Blank==true、Unknown==false、Manual==false、Answer 去空白后为空。
//
// 「不会」的题答案也是空的，但 Unknown/Manual 为真 → 一律放行，照旧记一次错；
// 「填了没判」的题 Blank 可能为 true，但 Answer 非空 → 放行；
// 勾了「算对」的题 Manual 为真 → 放行。
//
// fail-open：review_items 为空（Excel 回填 offline.js 就不发）、题号在 review_items
// 里找不到、同一题号既有空白记录又有明确记录，都一律放行。宁可漏拦，
// 绝不能因为一道护栏让正常提交失败。
package main

import "strings"

// filterBlankWordResults 把「确实没写的题」从 word_results 里剔掉，
// 其余原样保留，顺序不变。review_items 只是判据，本身不改动（快照要完整）。
func filterBlankWordResults(results []RecordResult, items []ReviewItem) []RecordResult {
	if len(results) == 0 || len(items) == 0 {
		return results
	}

	blank := make(map[int]bool, len(items))   // 该题号出现过「确实没写」的记录
	touched := make(map[int]bool, len(items)) // 该题号出现过明确写过 / 不会 / 算对的记录
	for _, it := range items {
		if it.Blank && !it.Unknown && !it.Manual && strings.TrimSpace(it.Answer) == "" {
			blank[it.Number] = true
		} else {
			touched[it.Number] = true
		}
	}
	if len(blank) == 0 {
		return results
	}

	out := make([]RecordResult, 0, len(results))
	for _, r := range results {
		if blank[r.Number] && !touched[r.Number] {
			continue
		}
		out = append(out, r)
	}
	return out
}
