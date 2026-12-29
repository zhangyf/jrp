package main

// analytics-compact 的单测：打包内容/顺序、读回落、命中后不再逐个小文件 GET、
// 以及「今天不打包」和日期严格校验（日期会拼进 COS key，不能乱传）。

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zhangyf/objstore"
)

func TestCompactAnalyticsDayPacksAllEvents(t *testing.T) {
	c := &concObjStore{memObjStore: newMemObjStore()}
	const n = 12
	seedAnalytics(c, "2026-12-20", n, -1)
	st := &Storage{lang: "ja", store: objstore.Store(c)}

	before, err := st.listAnalyticsEvents(context.Background(), "2026-12-20")
	if err != nil || len(before) != n {
		t.Fatalf("打包前读回 %d 条 err=%v", len(before), err)
	}
	got, err := compactAnalyticsDay(context.Background(), st, "2026-12-20")
	if err != nil || got != n {
		t.Fatalf("compact 返回 %d err=%v, want %d", got, err, n)
	}

	key := analyticsPackedKey(st, "2026-12-20")
	data, err := st.store.GetAll(context.Background(), key)
	if err != nil {
		t.Fatal("打包文件没写：" + err.Error())
	}
	var pack analyticsPack
	if jsonUnmarshal(data, &pack) != nil || pack.Count != n || pack.Date != "2026-12-20" {
		t.Fatalf("打包文件格式不对：%s", string(data)[:200])
	}
	if len(pack.Events) != n || pack.Events[0].Act != "a000" || pack.Events[n-1].Act != "a011" {
		t.Fatal("打包后事件顺序变了")
	}
	// 小对象一个都没删
	objs, _ := st.store.ListObjects(context.Background(), objstore.ListOptions{
		Prefix: st.analyticsKey("2026-12-20") + "/", Delimiter: ""})
	if len(objs) != n+1 {
		t.Errorf("打包后应有 %d 个小对象 + 1 个打包文件，实际 %d", n, len(objs))
	}
}

// countingObjStore 数 GetAll 次数，验证命中打包文件后只发 1 次读。
type countingObjStore struct {
	*memObjStore
	gets int
}

func (c *countingObjStore) GetAll(ctx context.Context, key string) ([]byte, error) {
	c.gets++
	return c.memObjStore.GetAll(ctx, key)
}

func TestListAnalyticsEventsPrefersPackedFile(t *testing.T) {
	c := &countingObjStore{memObjStore: newMemObjStore()}
	const n = 15
	seedAnalytics(&concObjStore{memObjStore: c.memObjStore}, "2026-12-21", n, -1)
	st := &Storage{lang: "ja", store: objstore.Store(c)}
	before, _ := st.listAnalyticsEvents(context.Background(), "2026-12-21")
	if c.gets != n {
		t.Fatalf("未命中时应逐个读 %d 次，实际 %d", n, c.gets)
	}
	if _, err := compactAnalyticsDay(context.Background(), st, "2026-12-21"); err != nil {
		t.Fatal(err)
	}
	c.gets = 0
	after, err := st.listAnalyticsEvents(context.Background(), "2026-12-21")
	if err != nil {
		t.Fatal(err)
	}
	if c.gets != 1 {
		t.Errorf("命中打包文件后应只读 1 次，实际 %d 次（收益被抵消了）", c.gets)
	}
	if len(after) != len(before) {
		t.Fatalf("事件数变了 %d -> %d", len(before), len(after))
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("第 %d 条事件变了：%v -> %v", i, before[i], after[i])
		}
	}
}

func TestCompactTargetDatesExcludesTodayAndValidates(t *testing.T) {
	c := &concObjStore{memObjStore: newMemObjStore()}
	today := time.Now().Format("2006-01-02")
	for _, d := range []string{"2026-12-18", "2026-12-19", today} {
		seedAnalytics(c, d, 2, -1)
	}
	st := &Storage{lang: "ja", store: objstore.Store(c)}

	dates, err := compactTargetDates(context.Background(), st, "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dates {
		if d == today {
			t.Fatal("今天的目录不能进打包列表")
		}
	}
	if len(dates) != 2 {
		t.Errorf("--all 应有 2 天，实际 %v", dates)
	}
	dates, err = compactTargetDates(context.Background(), st, "", 1, false)
	if err != nil || len(dates) != 1 || dates[0] != "2026-12-19" {
		t.Errorf("--days 1 应只取最近一天，实际 %v err=%v", dates, err)
	}
	for _, bad := range []string{"2026-12-1", "2026/12/18", "../../evil", today} {
		if _, err := compactTargetDates(context.Background(), st, bad, 0, false); err == nil {
			t.Errorf("非法日期 %q 必须被拒", bad)
		}
	}
	dates, err = compactTargetDates(context.Background(), st, "2026-12-18", 0, false)
	if err != nil || len(dates) != 1 || !strings.HasSuffix(analyticsPackedKey(st, dates[0]), analyticsPackedFile) {
		t.Errorf("--date 单天不对：%v err=%v", dates, err)
	}
}
