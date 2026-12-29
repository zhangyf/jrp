package main

// 用户行为报表并发读的单测（2026-12-29 修「管理后台好慢」）。
// 锁住两件事：并发度有上限（不能随埋点对象数膨胀）、
// 并发读回的事件顺序跟串行时一致（流转聚合依赖组内顺序）。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/zhangyf/objstore"
)

// concObjStore 包一层 memObjStore：GetAll 前睡一小会儿并记并发峰值。
type concObjStore struct {
	*memObjStore
	mu    sync.Mutex
	in    int
	peak  int
	delay time.Duration
}

func (c *concObjStore) GetAll(ctx context.Context, key string) ([]byte, error) {
	c.mu.Lock()
	c.in++
	if c.in > c.peak {
		c.peak = c.in
	}
	c.mu.Unlock()
	if c.delay > 0 {
		time.Sleep(c.delay)
	}
	c.mu.Lock()
	c.in--
	c.mu.Unlock()
	return c.memObjStore.GetAll(ctx, key)
}

func (c *concObjStore) peakNow() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peak
}

// 造一批埋点对象：key 按序，Act 带上序号方便验顺序；bad 的那条写坏 JSON。
func seedAnalytics(store *concObjStore, date string, n int, bad int) {
	prefix := (&Storage{lang: "ja"}).cosPrefix() + "/analytics/" + date + "/"
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("%s%09d_%04d.json", prefix, i*1000, i)
		if i == bad {
			store.PutObject(context.Background(), key, []byte("not json"))
			continue
		}
		ev := analyticsEvent{E: "action", UID: "u1", SID: "s1", Act: fmt.Sprintf("a%03d", i), T: int64(i)}
		store.PutObject(context.Background(), key, []byte(toJSON(ev)))
	}
}

func TestListAnalyticsEventsConcurrentKeepsOrder(t *testing.T) {
	store := &concObjStore{memObjStore: newMemObjStore(), delay: 2 * time.Millisecond}
	const n = 60
	seedAnalytics(store, "2026-12-29", n, 37) // 第 37 条坏 JSON，应被跳过
	st := &Storage{lang: "ja", store: objstore.Store(store)}

	got, err := st.listAnalyticsEvents(context.Background(), "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n-1 {
		t.Fatalf("读回 %d 条，want %d（坏 JSON 跳过一条）", len(got), n-1)
	}
	want := 0
	for _, ev := range got {
		if want == 37 {
			want++
		}
		if ev.Act != fmt.Sprintf("a%03d", want) {
			t.Fatalf("顺序乱了：第 %d 条是 %s，want a%03d", want, ev.Act, want)
		}
		want++
	}
	peak := store.peakNow()
	if peak <= 1 {
		t.Errorf("没并发起来，peak=%d", peak)
	}
	if peak > analyticsReadWorkers {
		t.Errorf("并发越界 peak=%d > %d", peak, analyticsReadWorkers)
	}
}

func TestHandleAnalyticsConcurrentDays(t *testing.T) {
	store := &concObjStore{memObjStore: newMemObjStore(), delay: time.Millisecond}
	dates := []string{"2026-12-27", "2026-12-28", "2026-12-29"}
	for _, d := range dates {
		seedAnalytics(store, d, 20, -1)
	}
	st := &Storage{lang: "ja", store: objstore.Store(store)}
	srv := &server{storage: st}

	req := httptest.NewRequest(http.MethodGet, "/api/analytics?days=7", nil)
	rec := httptest.NewRecorder()
	srv.handleAnalytics(rec, req, st)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Success      bool `json:"success"`
		ActionCounts []struct {
			K string `json:"k"`
			N int    `json:"n"`
		} `json:"action_counts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, a := range out.ActionCounts {
		total += a.N
	}
	if total != 60 {
		t.Errorf("三天合计 action=%d, want 60", total)
	}
	peak := store.peakNow()
	if peak > analyticsReadWorkers*analyticsDayWorkers {
		t.Errorf("总并发越界 peak=%d > %d", peak, analyticsReadWorkers*analyticsDayWorkers)
	}
}

// listOptsStore 记下 ListObjects 收到的选项，锁住并发列举参数不被以后重构掉。
type listOptsStore struct {
	*memObjStore
	last objstore.ListOptions
}

func (l *listOptsStore) ListObjects(ctx context.Context, opts objstore.ListOptions) ([]objstore.ObjectInfo, error) {
	l.last = opts
	return l.memObjStore.ListObjects(ctx, opts)
}

func TestListAnalyticsDatesUsesConcurrentList(t *testing.T) {
	l := &listOptsStore{memObjStore: newMemObjStore()}
	for _, d := range []string{"2026-12-27", "2026-12-29"} {
		seedAnalytics(&concObjStore{memObjStore: l.memObjStore}, d, 3, -1)
	}
	st := &Storage{lang: "ja", store: objstore.Store(l)}
	dates, err := st.listAnalyticsDates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(dates) != 2 || dates[0] != "2026-12-29" || dates[1] != "2026-12-27" {
		t.Errorf("日期倒序错：%v", dates)
	}
	if l.last.ListConcurrency != analyticsListConcurrency {
		t.Errorf("ListConcurrency=%d, want %d（列日期的并发遍历不能丢）", l.last.ListConcurrency, analyticsListConcurrency)
	}
	if l.last.Delimiter != "" {
		t.Errorf("Delimiter=%q, want 递归列举", l.last.Delimiter)
	}
}
