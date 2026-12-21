package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/zhangyf/jrp/internal/books"
	"github.com/zhangyf/jrp/internal/studyplan"
)

// /api/study-plan 学习设置（选教材 + 每天至少多少新词）。
//
//	GET  → 可选教材、当前设置、生效设置（含进度）、规则文案
//	POST → { "books":["nj3_up","nj3_down"], "daily_new":20 }
//
// 进度 lesson 不接受前端改：只由服务端按「这课的词都答过一次」推进。
// 体验版固定在上册前 4 课、N=20，只读。
func (s *server) handleStudyPlan(w http.ResponseWriter, r *http.Request, st *Storage) {
	list := books.DefaultBooks()
	if st.uid == trialUID {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusForbidden, map[string]interface{}{
				"success": false, "error": "体验版不能改学习计划",
			})
			return
		}
		fixed := StudySettings{Books: []string{"nj3_up"}, DailyNew: studyplan.DefaultDailyNew, Lesson: 4}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": true, "trial": true, "read_only": true,
			"books": list, "settings": fixed, "effective": fixed,
			"rules": studyplan.Rules(),
		})
		return
	}

	ctx := s.ctx()
	switch r.Method {
	case http.MethodGet, "":
		// 空方法名只是防御，正常是 GET。
	case http.MethodPost:
		var in struct {
			Books    []string `json:"books"`
			DailyNew int      `json:"daily_new"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{
				"success": false, "error": "bad body: " + err.Error(),
			})
			return
		}
		cur, err := st.DownloadStudySettings(ctx)
		if err != nil {
			cur = StudySettings{}
		}
		v, err := studyplan.Validate(StudySettings{Books: in.Books, DailyNew: in.DailyNew}, list)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{
				"success": false, "error": err.Error(),
			})
			return
		}
		v.Lesson = cur.Lesson           // 进度不归前端管
		v.LastNewDate = cur.LastNewDate // 今天发词标记也不归前端管
		v.Updated = time.Now().Format("2006-01-02")
		if err := st.UploadStudySettings(ctx, v); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"success": false, "error": err.Error(),
			})
			return
		}
		cur = v
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": true, "books": list, "settings": cur,
			"effective": s.effectiveSettings(ctx, st, cur),
			"rules":     studyplan.Rules(),
		})
		return
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"success": false, "error": "GET or POST only",
		})
		return
	}

	cur, err := st.DownloadStudySettings(ctx)
	if err != nil {
		cur = StudySettings{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true, "books": list, "settings": cur,
		"effective": s.effectiveSettings(ctx, st, cur),
		"rules":     studyplan.Rules(),
		"dry_run":   s.dryRun,
	})
}

// effectiveSettings 按档案最大课号初始化进度、按「答过一次」推进后给前端看。
func (s *server) effectiveSettings(ctx context.Context, st *Storage, raw StudySettings) StudySettings {
	bank, _ := st.DownloadWordBank(ctx)
	arc, err := st.LoadArchiveForRead(ctx, s.lang)
	var titles []string
	if err == nil {
		for _, g := range arc.Groups {
			titles = append(titles, g.Title)
		}
	}
	out := studyplan.ResolveSettings(raw, books.DefaultBooks(), bank,
		studyplan.InitialLesson(titles))
	if bank != nil && err == nil {
		known, answered := knownAnswered(arc)
		out.Lesson = studyplan.AdvanceLesson(bank, out, known, answered)
	}
	return out
}
