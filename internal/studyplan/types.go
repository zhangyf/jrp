// Package studyplan 存「学习设置」和「共享教材词表」两类数据模型与纯规则。
//
// 分工（2026-12-21 老师定的分层）：
//   - 词条内容（词形、中文释义、教材、课号、词性、备注、圆级）全站一份共享词表，
//     改一处所有账号同时生效；
//   - 个人档案的 7 列仍是每人一份的复习状态账本，词形列是主键、释义列当缓存；
//   - 每个人自己录入的词只在自己的账号下。
//
// 本包只依赖标准库 + internal/books，不碰 Storage / COS / HTTP，可独立单测。
package studyplan

import "github.com/zhangyf/jrp/internal/books"

const (
	// DefaultDailyNew 每天至少发多少个新词（老师 2026-12-21 定，N 默认 20）。
	DefaultDailyNew = 20
	// MaxDailyNew 上限，防止有人填个 5000 把页面拖死。
	MaxDailyNew = 200
)

// Settings 一个账号的学习设置，存在 users/<uid>/configs/study_plan.json。
//
// Lesson 是全局课号：注册表里上下册课号段连续不重叠（上册 0-24、下册 25-31），
// 所以一个数字就够，不需要 (book, lesson) 二元组。
// 零值表示「还没设置过」，ResolveSettings 会按档案最大课号初始化进度。
type Settings struct {
	Books    []string `json:"books"`
	DailyNew int      `json:"daily_new"`
	Lesson   int      `json:"lesson"`
	Updated  string   `json:"updated,omitempty"`

	// LastNewDate 上次发新词的日期（YYYY-MM-DD）。一天只发一次，
	// 否则每次 GET /api/plan 都会按课本顺序再补 N 个词。
	LastNewDate string `json:"last_new_date,omitempty"`
}

// WordBank 全站共享的教材词表，存 configs/word_bank.json（sharedBase）。
type WordBank struct {
	Version int        `json:"version"`
	Updated string     `json:"updated"`
	Items   []BankItem `json:"items"`
}

// BankItem 教材里的一个词。Group 是原档案里的分组标题，供按课建组时复用。
type BankItem struct {
	Word       string `json:"word"`
	Definition string `json:"definition"`
	Book       string `json:"book"`
	Lesson     int    `json:"lesson"`
	Group      string `json:"group,omitempty"`
	Pos        string `json:"pos,omitempty"`
	Sub        string `json:"sub,omitempty"`
	Note       string `json:"note,omitempty"`
	Circle     string `json:"circle,omitempty"`
}

// BookOf 按课号给词条定教材：跟 books.ForLesson 同一套回落，避免两处口径漂。
func BookOf(lesson int) string {
	return books.ForLesson(books.DefaultBooks(), lesson).ID
}
