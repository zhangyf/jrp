package studyplan

import (
	"reflect"
	"testing"

	"github.com/zhangyf/jrp/internal/books"
)

func testBank() *WordBank {
	return &WordBank{Items: []BankItem{
		{Word: "あ", Definition: "A", Book: "nj3_up", Lesson: 1},
		{Word: "い", Definition: "I", Book: "nj3_up", Lesson: 1},
		{Word: "う", Definition: "U", Book: "nj3_up", Lesson: 2},
		{Word: "え", Definition: "E", Book: "nj3_down", Lesson: 25},
	}}
}

func TestValidate(t *testing.T) {
	list := books.DefaultBooks()
	got, err := Validate(Settings{Books: []string{"nj3_down", "nj3_up", "nj3_up"}, DailyNew: 20}, list)
	if err != nil {
		t.Fatal(err)
	}
	// 按册顺序排好、去重，不按 ID 字典序。
	if !reflect.DeepEqual(got.Books, []string{"nj3_up", "nj3_down"}) {
		t.Fatalf("册顺序错: %v", got.Books)
	}
	for _, bad := range []Settings{
		{Books: []string{"nope"}, DailyNew: 20},
		{Books: []string{"nj3_up"}, DailyNew: 0},
		{Books: []string{"nj3_up"}, DailyNew: MaxDailyNew + 1},
		{DailyNew: 20},
	} {
		if _, err := Validate(bad, list); err == nil {
			t.Errorf("该拒没收: %+v", bad)
		}
	}
}

func TestResolveSettingsDefaults(t *testing.T) {
	list := books.DefaultBooks()
	// 新账号：档案没课号 → 落到词表最小课号，不能是 0（第0课没词，会永远发不出词）。
	s := ResolveSettings(Settings{}, list, testBank(), 0)
	if s.DailyNew != DefaultDailyNew || len(s.Books) != 2 || s.Lesson != 1 {
		t.Fatalf("默认不对: %+v", s)
	}
	// 存量账号：进度按档案最大课号，但不越词表最大课。
	s2 := ResolveSettings(Settings{}, list, testBank(), 29)
	if s2.Lesson != 25 {
		t.Fatalf("进度没被词表上限收住: %d", s2.Lesson)
	}
	// 用户改了 N 和教材，只选下册。
	s3 := ResolveSettings(Settings{Books: []string{"nj3_down"}, DailyNew: 5}, list, testBank(), 25)
	if s3.DailyNew != 5 || !reflect.DeepEqual(s3.Books, []string{"nj3_down"}) {
		t.Fatalf("自定义没生效: %+v", s3)
	}
}

func TestInitialLesson(t *testing.T) {
	got := InitialLesson([]string{
		"📖 第1课01 基础词（5/25）", "📖 第29课 生词表", "未分组", "追加词汇（8/7）",
	})
	if got != 29 {
		t.Fatalf("最大课号: %d", got)
	}
	if InitialLesson(nil) != 0 {
		t.Fatal("空档案应为 0")
	}
}

func TestPickNewWordsByLessonOrder(t *testing.T) {
	b := testBank()
	s := Settings{Books: []string{"nj3_up", "nj3_down"}, DailyNew: 20, Lesson: 25}
	known := map[string]bool{}
	got := PickNewWords(b, s, known, 3)
	want := []string{"あ", "い", "う"}
	var words []string
	for _, it := range got {
		words = append(words, it.Word)
	}
	if !reflect.DeepEqual(words, want) {
		t.Fatalf("没按课顺序发: %v", words)
	}
	// N 够用时不越过当前课：Lesson=1 只发第1课。
	s.Lesson = 1
	got = PickNewWords(b, s, map[string]bool{}, 10)
	if len(got) != 2 || got[1].Word != "い" {
		t.Fatalf("越过当前课了: %+v", got)
	}
	// 已进档案的词跳过。
	got = PickNewWords(b, s, map[string]bool{"あ": true}, 10)
	if len(got) != 1 || got[0].Word != "い" {
		t.Fatalf("没跳过已发词: %+v", got)
	}
}

func TestAdvanceLessonNeedsAllAnswered(t *testing.T) {
	b := testBank()
	s := Settings{Books: []string{"nj3_up", "nj3_down"}, Lesson: 1}
	known := map[string]bool{"あ": true, "い": true}
	answered := map[string]bool{"あ": true} // 第1课还有一个没答过
	if got := AdvanceLesson(b, s, known, answered); got != 1 {
		t.Fatalf("没答完不该进课: %d", got)
	}
	answered["い"] = true
	if got := AdvanceLesson(b, s, known, answered); got != 2 {
		t.Fatalf("答完该进第2课: %d", got)
	}
	// 第2课词还没进档案 → 停在第2课，不会一路跳到 25。
	if got := AdvanceLesson(b, Settings{Books: s.Books, Lesson: 2}, known, answered); got != 2 {
		t.Fatalf("空跳了: %d", got)
	}
}
