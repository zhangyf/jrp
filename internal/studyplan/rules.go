package studyplan

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/zhangyf/jrp/internal/books"
	"github.com/zhangyf/jrp/internal/words"
)

// ---------- 解析 ----------

// ParseSettings 解析设置对象。空/坏数据都当「没设置过」，由 ResolveSettings 补默认。
func ParseSettings(data []byte) (Settings, error) {
	if len(data) == 0 {
		return Settings{}, nil
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// ParseWordBank 解析共享词表。
func ParseWordBank(data []byte) (*WordBank, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("共享教材词表为空")
	}
	var b WordBank
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	if len(b.Items) == 0 {
		return nil, fmt.Errorf("共享教材词表里没有词")
	}
	return &b, nil
}

// ---------- 设置 ----------

// Validate 校验用户提交的设置：教材 ID 必须在注册表里，N 落在 1..MaxDailyNew。
// Lesson 不接受前端改 —— 进度只由服务端按「这课的词都答过一次」推进。
func Validate(s Settings, list []books.Book) (Settings, error) {
	out := Settings{DailyNew: s.DailyNew, Lesson: s.Lesson}
	seen := map[string]bool{}
	for _, id := range s.Books {
		id = strings.TrimSpace(id)
		if _, ok := books.Find(list, id); !ok {
			return out, fmt.Errorf("没有这套教材：%s", id)
		}
		if !seen[id] {
			seen[id] = true
			out.Books = append(out.Books, id)
		}
	}
	if len(out.Books) == 0 {
		return out, fmt.Errorf("至少要选一套教材")
	}
	if out.DailyNew <= 0 || out.DailyNew > MaxDailyNew {
		return out, fmt.Errorf("每日新词数要在 1~%d 之间", MaxDailyNew)
	}
	sort.Slice(out.Books, func(i, j int) bool {
		return books.OrderOf(list, out.Books[i]) < books.OrderOf(list, out.Books[j])
	})
	return out, nil
}

// ResolveSettings 没有设置对象（或值不合法）时给内置默认：
// 教材全选注册表里的册、N=20、进度按档案最大课号初始化。
//
// 新账号档案是空的 → initialLesson 为 0，这里回落到「选中教材里词表最小的课号」，
// 否则第 0 课没词，永远发不出新词。
func ResolveSettings(raw Settings, list []books.Book, bank *WordBank, initialLesson int) Settings {
	booksAll := make([]string, 0, len(list))
	for _, b := range list {
		booksAll = append(booksAll, b.ID)
	}
	out := Settings{Books: booksAll, DailyNew: DefaultDailyNew, Lesson: initialLesson}
	if len(raw.Books) > 0 {
		if v, err := Validate(Settings{Books: raw.Books, DailyNew: DefaultDailyNew}, list); err == nil {
			out.Books = v.Books
		}
	}
	if raw.DailyNew > 0 && raw.DailyNew <= MaxDailyNew {
		out.DailyNew = raw.DailyNew
	}
	if raw.Lesson > 0 {
		out.Lesson = raw.Lesson
	}
	min := FirstLesson(bank, out.Books)
	if out.Lesson < min {
		out.Lesson = min
	}
	if max := LastLesson(bank, out.Books); max > 0 && out.Lesson > max {
		out.Lesson = max
	}
	return out
}

// InitialLesson 从档案分组标题里取最大课号，供存量账号第一次启用时定进度。
// 「未分组」「追加词汇（8/7）」这类没有课号的组提不出数字，自动跳过。
func InitialLesson(groupTitles []string) int {
	max := 0
	for _, t := range groupTitles {
		if n := words.LessonOfGroup(t); n > max {
			max = n
		}
	}
	return max
}

// Rules 设置页要讲清楚的隐性规则。两端只渲染这一份文案，不各写一份。
func Rules() []string {
	return []string{
		"每天至少发 N 个新词；教材词表学完、或当前课还没答完时，新词会自动减少，不会硬凑。",
		"每天的总题数不设上限：新词之外还有按记忆曲线到期的复习词，到期多少就出多少。",
		"一课的词都答过一次才进下一课；造句题只覆盖到已学到的课。",
		"自己录入的词只存在你的账号里，录入后最早次日出现在练习中，按同一套记忆曲线复习。",
	}
}

// ---------- 词表查询 ----------

// selected 判断一个词条是否属于选中的教材。存量词条 Book 为空时按课号回落。
func (it BankItem) selected(booksSet map[string]bool) bool {
	if it.Book == "" {
		return booksSet[BookOf(it.Lesson)]
	}
	return booksSet[it.Book]
}

func bookSet(ids []string) map[string]bool {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// lessonsOf 选中教材在词表里出现过的课号，升序去重。
func lessonsOf(bank *WordBank, ids []string) []int {
	if bank == nil {
		return nil
	}
	set := bookSet(ids)
	seen := map[int]bool{}
	for _, it := range bank.Items {
		if it.selected(set) && !seen[it.Lesson] {
			seen[it.Lesson] = true
		}
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// FirstLesson / LastLesson 选中教材里词表覆盖的最小/最大课号。
func FirstLesson(bank *WordBank, ids []string) int {
	ls := lessonsOf(bank, ids)
	if len(ls) == 0 {
		return 0
	}
	return ls[0]
}

func LastLesson(bank *WordBank, ids []string) int {
	ls := lessonsOf(bank, ids)
	if len(ls) == 0 {
		return 0
	}
	return ls[len(ls)-1]
}

// LessonsSummary 课号 → 词数，供 CLI 体检输出。
func LessonsSummary(bank *WordBank) map[int]int {
	out := map[int]int{}
	if bank == nil {
		return out
	}
	for _, it := range bank.Items {
		out[it.Lesson]++
	}
	return out
}

// WordsOfLesson 某一课的词表词条，按词表原顺序（= 课本顺序）。
func WordsOfLesson(bank *WordBank, ids []string, lesson int) []BankItem {
	if bank == nil {
		return nil
	}
	set := bookSet(ids)
	var out []BankItem
	for _, it := range bank.Items {
		if it.Lesson == lesson && it.selected(set) {
			out = append(out, it)
		}
	}
	return out
}

// PickNewWords 按课本顺序挑今天要发的新词，凑够 n 个就停。
//
// 只从「已学范围」取：当前课以及更前面的课里还没进个人档案的词。
// 不越过当前课 —— 老师定的口径是「这课的词都答过一次才进下一课」。
// 存量账号启用时，前面课里没答过的挂起词会在这里排队发出来。
func PickNewWords(bank *WordBank, s Settings, known map[string]bool, n int) []BankItem {
	if bank == nil || n <= 0 {
		return nil
	}
	var out []BankItem
	for _, lesson := range lessonsOf(bank, s.Books) {
		if lesson > s.Lesson {
			break
		}
		for _, it := range WordsOfLesson(bank, s.Books, lesson) {
			if it.Word == "" || known[it.Word] {
				continue
			}
			out = append(out, it)
			known[it.Word] = true // 同一次挑选中不重复
			if len(out) >= n {
				return out
			}
		}
	}
	return out
}

// AdvanceLesson 从当前课往后推进：一课的词都进了档案且都答过一次，才能进下一课。
// 空课（词表里没有词的课号）直接跳过。返回新的课号。
//
// known = 词在个人档案里；answered = ReviewCount > 0。
// 挂起（hold）不参与判据 —— 按课发词后 hold 开关已取消。
func AdvanceLesson(bank *WordBank, s Settings, known, answered map[string]bool) int {
	lesson := s.Lesson
	lessons := lessonsOf(bank, s.Books)
	for {
		cur := WordsOfLesson(bank, s.Books, lesson)
		if len(cur) > 0 {
			for _, it := range cur {
				if !known[it.Word] || !answered[it.Word] {
					return lesson
				}
			}
		}
		next := 0
		for _, n := range lessons {
			if n > lesson {
				next = n
				break
			}
		}
		if next == 0 {
			return lesson
		}
		lesson = next
	}
}
