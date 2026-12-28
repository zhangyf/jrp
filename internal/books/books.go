// Package books 定义「教材（课本）」命名空间。
//
// 背景：jrp 原来把「第N课」当全局主键，隐含唯一教材《新标准日本语 初级（第三版）》
// 上下册。引入第二套教材后课号会撞车，所以升级成 (book, lesson)。
//
// 零迁移：存量对象没有 book 字段时，按课号段回落到默认教材；注册表本身内置在代码里，
// COS `configs/books.json` 只是可选覆盖（读不到就用内置的），不要求先写线上数据。
package books

import (
	"regexp"
	"strconv"
	"strings"
)

// Book 一套教材（一册课本）。
type Book struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	LessonFrom int    `json:"lesson_from"`
	LessonTo   int    `json:"lesson_to"`
	Active     bool   `json:"active"`

	// Order 学习顺序（按册推进时用）。没写就按数组下标 +1 兜底，
	// 所以 COS configs/books.json 里的存量覆盖不需要补字段。
	// ⚠️ 不能拿 ID 字典序当顺序："nj3_down" < "nj3_up"，会把下册排到上册前面。
	Order int `json:"order,omitempty"`
}

// DefaultBooks 内置的教材表。课号段连续、上下册不重叠，所以旧的 ?lesson=N 仍然唯一。
// 下册到 32 课：第32课入库后知识点、汇编、课本句库、回炉变形句与共享教材词表
// 都已覆盖该课，原来只登记到 31，ForLesson(32) 会回落到上册（2026-12-28 核实）。
// 每入库新的一课都要把下册 LessonTo 同步往后推一格。
func DefaultBooks() []Book {
	return []Book{
		{ID: "nj3_up", Name: "新标准日本语初级（第三版）上册", LessonFrom: 0, LessonTo: 24, Active: true, Order: 1},
		{ID: "nj3_down", Name: "新标准日本语初级（第三版）下册", LessonFrom: 25, LessonTo: 32, Active: false, Order: 2},
	}
}

// OrderOf 教材的学习顺序；未知 ID 给 0，排在最前（跟旧的字符串排序里空串一致）。
func OrderOf(list []Book, id string) int {
	if id == "" {
		return 0
	}
	for i, b := range list {
		if b.ID == id {
			if b.Order > 0 {
				return b.Order
			}
			return i + 1
		}
	}
	return 0
}

// Find 按 ID 找教材。
func Find(list []Book, id string) (Book, bool) {
	for _, b := range list {
		if b.ID == id {
			return b, true
		}
	}
	return Book{}, false
}

// ForLesson 按课号回落教材：落在某册的课号段里就用那册，否则用第一册。
func ForLesson(list []Book, lesson int) Book {
	for _, b := range list {
		if lesson >= b.LessonFrom && lesson <= b.LessonTo {
			return b
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return Book{}
}

// Active 当前出题用的教材；没显式标记时取第一册。
func Active(list []Book) Book {
	for _, b := range list {
		if b.Active {
			return b
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return Book{}
}

// 文件名前缀 → 教材 ID。知识点/汇编文档都以课本名开头，例如
// 「标准日本语初级上册_第11课知识点.md」。
var docPrefixes = map[string]string{
	"标准日本语初级上册": "nj3_up",
	"标准日本语初级下册": "nj3_down",
}

var lessonRe = regexp.MustCompile(`第(\d+)课`)

// ParseDocName 从知识点/汇编文档名里拆出 (教材 ID, 课号)。
// 没有课本前缀时按课号段回落，兼容存量「第13课知识点.md」这类老文件。
func ParseDocName(name string, list []Book) (string, int, bool) {
	base := name
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	m := lessonRe.FindStringSubmatch(base)
	if len(m) != 2 {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return "", 0, false
	}
	for prefix, id := range docPrefixes {
		if strings.HasPrefix(base, prefix) {
			return id, n, true
		}
	}
	return ForLesson(list, n).ID, n, true
}

// LessonLabel 复合课名，供分组/排序用：「nj3_up/第11课」。
// 存量数据不带 book 时仍是「第11课」，SortLessons 两种都能排。
func LessonLabel(bookID, lesson string) string {
	if bookID == "" {
		return lesson
	}
	if strings.Contains(lesson, "/") {
		return lesson
	}
	return bookID + "/" + lesson
}

// BookOfLessonLabel 从复合课名里取教材 ID：「nj3_up/第11课」→「nj3_up」，
// 存量「第11课」返回空串（调用方按默认教材处理）。
func BookOfLessonLabel(label string) string {
	if i := strings.Index(label, "/"); i > 0 {
		return label[:i]
	}
	return ""
}

// ContainsLesson 这套教材是否包含该课号。CLI 用它挡住跨教材的误查：
// --book nj3_up --lesson 26 不该去翻上册的汇编文档。
func ContainsLesson(b Book, lesson int) bool {
	return lesson >= b.LessonFrom && lesson <= b.LessonTo
}
