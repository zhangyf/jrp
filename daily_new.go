package main

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/zhangyf/jrp/internal/books"
	"github.com/zhangyf/jrp/internal/review"
	"github.com/zhangyf/jrp/internal/studyplan"
	"github.com/zhangyf/jrp/internal/words"
)

// 按课发新词。
//
// 词条内容的唯一来源是共享教材词表；个人档案的 7 列是复习状态账本。
// 发词 = 把词表里「已学范围里还没进档案」的词按课本顺序补进个人档案，
// 状态「🔄待测试」；之后 BuildDuePlan 会因为这些词 LastReview 为空而判到期，
// 和按艾宾浩斯间隔到期的老词一起出题，/api/record 照常累计曲线。
//
// ⚠️ 词表读不到时 ready=false，跳过发词、走原出题路径。这是「数据没就绪」，
// 不是「读不到就回落个人档案」的双读 —— 跟 ComposeSentences 里句库读不到
// 就当天没有加餐是同一个既有套路，保证部署不依赖线上数据的上传顺序。

// planContext 一次拉计划时共用的上下文：词表 + 生效设置 + 当前课号。
type planContext struct {
	bank     *WordBank
	settings StudySettings // 生效设置（含默认值和推进后的进度）
	raw      StudySettings // 落盘的原始设置，用于写回进度/发词日期
	ready    bool
}

func loadPlanContext(ctx context.Context, st *Storage, arc *Archive) planContext {
	pc := planContext{}
	bank, err := st.DownloadWordBank(ctx)
	if err != nil {
		return pc
	}
	pc.bank, pc.ready = bank, true
	raw, err := st.DownloadStudySettings(ctx)
	if err != nil {
		raw = StudySettings{}
	}
	pc.raw = raw
	var titles []string
	for _, g := range arc.Groups {
		titles = append(titles, g.Title)
	}
	pc.settings = studyplan.ResolveSettings(raw, books.DefaultBooks(), bank,
		studyplan.InitialLesson(titles))
	known, answered := knownAnswered(arc)
	pc.settings.Lesson = studyplan.AdvanceLesson(bank, pc.settings, known, answered)
	return pc
}

func knownAnswered(arc *Archive) (map[string]bool, map[string]bool) {
	known := map[string]bool{}
	answered := map[string]bool{}
	if arc == nil {
		return known, answered
	}
	for _, w := range review.AllWords(arc.Groups) {
		known[w.Word] = true
		if w.ReviewCount > 0 {
			answered[w.Word] = true
		}
	}
	return known, answered
}

// applyDailyNewWords 给今天补 N 个新词，返回发词后的档案与文件名。
//
// 只在「今天」调用；过去补做、未来预告都不发词（跟 handlePlan 的写口径一致）。
// 一课的词都答过一次才进下一课，进度变化写回个人设置。
func (s *server) applyDailyNewWords(ctx context.Context, st *Storage, arc *Archive,
	filename string, pc planContext, targetDate time.Time) (*Archive, string, int, error) {

	if !pc.ready || pc.bank == nil {
		return arc, filename, 0, nil
	}
	dateStr := targetDate.Format("2006-01-02")
	if pc.raw.LastNewDate == dateStr {
		return arc, filename, 0, nil // 今天已经发过，不当天重复补词
	}
	known, _ := knownAnswered(arc)
	picks := studyplan.PickNewWords(pc.bank, pc.settings, known, pc.settings.DailyNew)
	if len(picks) == 0 {
		// 没新词可发 = 词表学到头或当前课没答完，纯复习，不是错误。
		s.persistPlanState(ctx, st, pc, dateStr)
		return arc, filename, 0, nil
	}

	// 按课分组，一次 Add 一个组；Add 自己管版本、changelog、上传档案。
	byLesson := map[int][]WordToAdd{}
	var lessons []int
	for _, it := range picks {
		if _, ok := byLesson[it.Lesson]; !ok {
			lessons = append(lessons, it.Lesson)
		}
		byLesson[it.Lesson] = append(byLesson[it.Lesson], WordToAdd{
			Word: it.Word, Definition: it.Definition,
		})
	}
	sort.Ints(lessons)
	cfg := LangConfigs[s.lang]
	added := 0
	for _, lesson := range lessons {
		out, err := words.Add(ctx, st, words.Params{
			Group:  fmt.Sprintf("第%d课", lesson),
			Items:  byLesson[lesson],
			Lang:   s.lang,
			Format: words.Format{Name: cfg.Name, WordColumn: cfg.WordColumn, FilePrefix: cfg.FilePrefix},
			Now:    time.Now,
			// Meta=nil：教材词的内容在共享词表里，不再往个人词性表写一份。
		})
		if err != nil {
			return arc, filename, added, fmt.Errorf("发第%d课新词失败：%w", lesson, err)
		}
		added += out.Added
		filename = out.NewFilename
	}

	// words.Add 改的是它自己读到的档案，这里重新拉一份给调用方继续出题。
	cur, curFilename, err := st.EnsureArchive(ctx, s.lang)
	if err != nil {
		return arc, filename, added, fmt.Errorf("发词后重读档案失败：%w", err)
	}
	s.persistPlanState(ctx, st, pc, dateStr)
	return cur, curFilename, added, nil
}

// persistPlanState 只把推进后的课号和「今天发过词」写回个人设置；
// 不把生效默认值写成用户设置。写失败不影响今天出题，下次会再算。
func (s *server) persistPlanState(ctx context.Context, st *Storage, pc planContext, dateStr string) {
	raw := pc.raw
	if raw.LastNewDate == dateStr && raw.Lesson == pc.settings.Lesson {
		return
	}
	raw.Lesson = pc.settings.Lesson
	raw.LastNewDate = dateStr
	raw.Updated = time.Now().Format("2006-01-02")
	_ = st.UploadStudySettings(ctx, raw)
}
