package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/zhangyf/jrp/internal/books"
	"github.com/zhangyf/jrp/internal/studyplan"
	"github.com/zhangyf/jrp/internal/words"
)

// runWordBank 共享教材词表的导出 / 上传 / 体检。
//
//	jrp --lang ja word-bank --export word_bank.json   从个人档案 + 词性表生成（只读 COS）
//	jrp --lang ja word-bank --file word_bank.json     上传覆盖（管理员动作，需单独确认）
//	jrp --lang ja word-bank --dump                   下载并打印统计
//
// 只收「组名里有第N课」的词；「未分组」「追加词汇（8/7）」这类个人录入词不进共享表。
func runWordBank(fs *flag.FlagSet, lang string) {
	export := fs.String("export", "", "从个人档案导出共享词表到本地 JSON（不上传）")
	file := fs.String("file", "", "本地词表 JSON 路径，上传覆盖 COS 上的共享词表")
	dump := fs.Bool("dump", false, "下载 COS 词表并打印统计")
	_ = fs.Parse(cmdArgs)

	st, err := NewStorage(lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()

	switch {
	case *export != "":
		b, skipped, err := exportWordBank(ctx, st, lang)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if err := writeJSONFile(*export, b); err != nil {
			fmt.Fprintf(os.Stderr, "Error: 写本地文件失败：%v\n", err)
			os.Exit(1)
		}
		outputResult(map[string]interface{}{
			"success": true, "command": "word-bank", "export": *export,
			"items": len(b.Items), "lessons": len(studyplan.LessonsSummary(b)),
			"skipped_personal": skipped,
			"hint":             "只生成本地文件，没有上传 COS；确认后用 --file 上传",
		})
	case *file != "":
		var b WordBank
		if err := readJSONFile(*file, &b); err != nil {
			fmt.Fprintf(os.Stderr, "Error: 读取本地词表失败：%v\n", err)
			os.Exit(1)
		}
		if len(b.Items) == 0 {
			fmt.Fprintln(os.Stderr, "Error: 词表里没有词，拒绝覆盖")
			os.Exit(1)
		}
		if b.Updated == "" {
			b.Updated = time.Now().Format("2006-01-02")
		}
		if err := st.UploadWordBank(ctx, &b); err != nil {
			fmt.Fprintf(os.Stderr, "Error: 上传共享词表失败：%v\n", err)
			os.Exit(1)
		}
		outputResult(map[string]interface{}{
			"success": true, "command": "word-bank", "uploaded": len(b.Items),
			"lessons": len(studyplan.LessonsSummary(&b)),
		})
	default:
		b, err := st.DownloadWordBank(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		outputResult(map[string]interface{}{
			"success": true, "command": "word-bank", "dump": *dump,
			"items": len(b.Items), "lessons": studyplan.LessonsSummary(b),
			"updated": b.Updated, "version": b.Version,
		})
	}
}

// exportWordBank 从 owner 档案 + 共享词性表生成共享词表（纯读，不落 COS）。
func exportWordBank(ctx context.Context, st *Storage, lang string) (*WordBank, int, error) {
	arc, err := st.LoadArchiveForRead(ctx, lang)
	if err != nil {
		return nil, 0, err
	}
	meta, err := st.DownloadWordMeta(ctx)
	if err != nil || meta == nil {
		meta = &WordMeta{Items: map[string]WordPOS{}}
	}
	b := &WordBank{Version: 1, Updated: time.Now().Format("2006-01-02")}
	skipped := 0
	for _, g := range arc.Groups {
		lesson := words.LessonOfGroup(g.Title)
		if lesson <= 0 {
			skipped += len(g.Words)
			continue
		}
		for _, w := range g.Words {
			if strings.TrimSpace(w.Word) == "" {
				continue
			}
			it := BankItem{
				Word:       w.Word,
				Definition: w.Definition,
				Book:       studyplan.BookOf(lesson),
				Lesson:     lesson,
				Group:      g.Title,
			}
			if p, ok := meta.Items[w.Word]; ok {
				it.Pos, it.Sub, it.Note, it.Circle = p.Pos, p.Sub, p.Note, p.Circle
			}
			b.Items = append(b.Items, it)
		}
	}
	return b, skipped, nil
}

// runStudyPlan 看/改个人学习设置（CLI 走的是 owner 号）。
func runStudyPlan(fs *flag.FlagSet, lang string) {
	bookList := fs.String("books", "", "选中的教材 ID，逗号分隔")
	daily := fs.Int("daily-new", 0, "每天至少发多少个新词")
	reset := fs.Bool("reset", false, "删除个人设置，回默认值")
	_ = fs.Parse(cmdArgs)

	st, err := NewStorage(lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	if *reset {
		if err := st.DeleteStudySettings(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		outputResult(map[string]interface{}{"success": true, "command": "study-plan", "reset": true})
		return
	}
	cur, err := st.DownloadStudySettings(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if *bookList != "" || *daily > 0 {
		next := StudySettings{Books: cur.Books, DailyNew: cur.DailyNew, Lesson: cur.Lesson}
		if *bookList != "" {
			next.Books = strings.Split(*bookList, ",")
		}
		if *daily > 0 {
			next.DailyNew = *daily
		}
		v, err := studyplan.Validate(next, books.DefaultBooks())
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		v.Lesson = next.Lesson
		v.Updated = time.Now().Format("2006-01-02")
		if err := st.UploadStudySettings(ctx, v); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		cur = v
	}
	// 展示生效值（含按档案初始化的进度）。
	arc, err := st.LoadArchiveForRead(ctx, lang)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	var titles []string
	for _, g := range arc.Groups {
		titles = append(titles, g.Title)
	}
	bank, bankErr := st.DownloadWordBank(ctx)
	effective := studyplan.ResolveSettings(cur, books.DefaultBooks(), bank,
		studyplan.InitialLesson(titles))
	outputResult(map[string]interface{}{
		"success": true, "command": "study-plan", "stored": cur,
		"effective": effective, "word_bank_ok": bankErr == nil,
	})
}
