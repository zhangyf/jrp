package main

// 用户行为埋点的「按天合并」命令（2026-12-29）。
//
// 背景：web/track.js 一条事件写一个小 COS 对象（COS 没有 append，一条一对象
// 才无并发冲突）。一天几百条，30 天报表就是 2357 次 GET，实测 1.95 秒。
// 合并只是事后收尾：把某天目录里的小对象读出来拼成一个数组，写成一个
// _events.json；**不改上报路径、不删小文件**。报表复用本来就要做的按天
// ListObjects 结果优先读打包文件，所以命中后不再逐个小对象 GET。
//
// ⛔ 今天不打：今天还在不停写新事件，打完立刻少一截。今天的目录永远走回落。
// 定时任务每天重打「最近 N 天（除今天）」，覆盖离线补传晚到的事件（事件按
// 客户端时间戳归目录，一条三天前的事件今天才到会落进三天前那个目录）。

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/zhangyf/objstore"
)

const analyticsPackedFile = "_events.json"

// analyticsPack 是某天的打包文件格式，放进 analytics/<date>/_events.json。
type analyticsPack struct {
	Date     string           `json:"date"`
	Count    int              `json:"count"`
	PackedAt string           `json:"packed_at"`
	Events   []analyticsEvent `json:"events"`
}

func analyticsPackedKey(s *Storage, date string) string {
	return s.analyticsKey(date) + "/" + analyticsPackedFile
}

// compactAnalyticsDay 把某天的小事件对象打成一个数组文件。
// 返回事件数；dryRun 时不写 COS（跟其它 Upload* 一致）。
func compactAnalyticsDay(ctx context.Context, s *Storage, date string) (int, error) {
	objs, err := s.store.ListObjects(ctx, objstore.ListOptions{Prefix: s.analyticsKey(date) + "/", Delimiter: ""})
	if err != nil {
		return 0, err
	}
	sort.Slice(objs, func(i, j int) bool { return objs[i].Key < objs[j].Key })
	evs, err := s.readAnalyticsObjects(ctx, objs)
	if err != nil {
		return 0, err
	}
	if len(evs) == 0 {
		return 0, nil
	}
	if s.dryRun {
		return len(evs), nil
	}
	pack := analyticsPack{
		Date: date, Count: len(evs), Events: evs,
		PackedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	return len(evs), s.store.PutObject(ctx, analyticsPackedKey(s, date), []byte(toJSON(pack)))
}

// compactTargetDates 算出要打包的日期（都已排除今天），按天倒序。
func compactTargetDates(ctx context.Context, s *Storage, only string, days int, all bool) ([]string, error) {
	today := time.Now().Format("2006-01-02")
	if only != "" {
		if len(only) != 10 {
			return nil, fmt.Errorf("日期格式不对：%s（要 YYYY-MM-DD）", only)
		}
		if _, err := time.Parse("2006-01-02", only); err != nil {
			return nil, fmt.Errorf("日期格式不对：%s", only)
		}
		if only == today {
			return nil, fmt.Errorf("今天的目录不能打包：%s（还在写新事件）", only)
		}
		return []string{only}, nil
	}
	dates, err := s.listAnalyticsDates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(dates))
	for _, d := range dates {
		if d == today {
			continue // 今天永远走回落
		}
		if !all && days > 0 && len(out) >= days {
			break
		}
		out = append(out, d)
	}
	if !all && days <= 0 {
		return nil, fmt.Errorf("要指定 --date / --days N / --all 之一")
	}
	return out, nil
}

func runAnalyticsCompact(fs *flag.FlagSet, lang string) {
	only := fs.String("date", "", "只打包这一天（YYYY-MM-DD，不许是今天）")
	days := fs.Int("days", 0, "打包最近 N 个有数据的日期（不含今天），定时任务用")
	all := fs.Bool("all", false, "打包全部历史日期（不含今天），首次上线补历史用")
	dryRun := fs.Bool("dry-run", false, "只报告会打包哪些天，不写 COS")
	fs.Parse(cmdArgs)

	st, err := NewStorage(lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	st.SetDryRun(*dryRun)
	ctx := context.Background()

	dates, err := compactTargetDates(ctx, st, *only, *days, *all)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	type row struct {
		Date   string `json:"date"`
		Events int    `json:"events"`
		Key    string `json:"key"`
	}
	rows := make([]row, 0, len(dates))
	total := 0
	for _, d := range dates {
		n, err := compactAnalyticsDay(ctx, st, d)
		if err != nil {
			fmt.Fprintf(os.Stderr, "打包 %s 失败：%v\n", d, err)
			os.Exit(1)
		}
		if n == 0 {
			continue
		}
		total += n
		rows = append(rows, row{Date: d, Events: n, Key: analyticsPackedKey(st, d)})
	}
	outputResult(map[string]interface{}{
		"success": true, "command": "analytics-compact", "dry_run": *dryRun,
		"dates": len(rows), "total_events": total, "packed": rows,
		"note": "小对象没有删除；今天的目录不打包，报表读不到打包文件时自动回落逐对象读",
	})
}
