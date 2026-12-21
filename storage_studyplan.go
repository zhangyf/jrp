package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zhangyf/jrp/internal/studyplan"
)

// 共享教材词表 / 个人学习设置的 COS 读写。
//
// 分层（2026-12-21）：
//   - 词表在 sharedBase（全站一份，词条内容的唯一来源）；
//   - 设置在 personalBase（每人一份，跟档案同层）。
//
// 读不到词表是**故障**，直接报错 —— 不做「读不到就回落个人档案」的双读，
// 读不到设置是正常状态（还没设置过），返回零值由 ResolveSettings 补默认。

const wordBankCosKey = "configs/word_bank.json"
const studySettingsCosKey = "configs/study_plan.json"

func (s *Storage) wordBankKey() string { return s.sharedBase() + "/" + wordBankCosKey }

func (s *Storage) studySettingsKey() string { return s.personalBase() + "/" + studySettingsCosKey }

// DownloadWordBank 读共享词表；COS 上没有或内容坏掉都返回 error。
func (s *Storage) DownloadWordBank(ctx context.Context) (*WordBank, error) {
	data, err := s.store.GetAll(ctx, s.wordBankKey())
	if err != nil {
		return nil, fmt.Errorf("读取共享教材词表失败：%w", err)
	}
	b, err := studyplan.ParseWordBank(data)
	if err != nil {
		return nil, fmt.Errorf("解析共享教材词表失败：%w", err)
	}
	return b, nil
}

// UploadWordBank 写共享词表（CLI 导词时用）。演练模式不落盘。
func (s *Storage) UploadWordBank(ctx context.Context, b *WordBank) error {
	if s.dryRun {
		return nil
	}
	return s.store.PutObject(ctx, s.wordBankKey(), []byte(toJSON(b)))
}

// DownloadStudySettings 读个人设置；对象不存在当「没设置过」，不报错。
func (s *Storage) DownloadStudySettings(ctx context.Context) (StudySettings, error) {
	data, err := s.store.GetAll(ctx, s.studySettingsKey())
	if err != nil {
		return StudySettings{}, nil
	}
	return studyplan.ParseSettings(data)
}

// UploadStudySettings 写个人设置。
func (s *Storage) UploadStudySettings(ctx context.Context, c StudySettings) error {
	if s.dryRun {
		return nil
	}
	return s.store.PutObject(ctx, s.studySettingsKey(), []byte(toJSON(c)))
}

// DeleteStudySettings 删个人设置（回到默认）。
func (s *Storage) DeleteStudySettings(ctx context.Context) error {
	if s.dryRun {
		return nil
	}
	return s.deleteObjectIgnore404(ctx, s.studySettingsKey())
}

// ---------- 个人词性表 ----------
//
// 「录生词顺手写词性」原来写到共享 word_meta.json（2026-11-13）。词条内容改成
// 共享词表后，个人录入的词只在自己账号下，词性也得跟着留在个人目录，
// 否则 A 录一个词会把它的词性写进全站共享表。

func (s *Storage) personalWordMetaKey() string {
	return s.personalBase() + "/word_meta.json"
}

func (s *Storage) DownloadPersonalWordMeta(ctx context.Context) (*WordMeta, error) {
	data, err := s.store.GetAll(ctx, s.personalWordMetaKey())
	if err != nil {
		return &WordMeta{Items: map[string]WordPOS{}}, nil
	}
	var m WordMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return &WordMeta{Items: map[string]WordPOS{}}, nil
	}
	if m.Items == nil {
		m.Items = map[string]WordPOS{}
	}
	return &m, nil
}

func (s *Storage) UploadPersonalWordMeta(ctx context.Context, m *WordMeta) error {
	if s.dryRun {
		return nil
	}
	return s.store.PutObject(ctx, s.personalWordMetaKey(), []byte(toJSON(m)))
}

// DownloadEffectiveWordMeta 展示用的合并词性表：共享教材词表那份打底，
// 个人录入词那份覆盖同名条目（正常不冲突）。
func (s *Storage) DownloadEffectiveWordMeta(ctx context.Context) (*WordMeta, error) {
	shared, err := s.DownloadWordMeta(ctx)
	if err != nil {
		return nil, err
	}
	personal, err := s.DownloadPersonalWordMeta(ctx)
	if err != nil {
		return shared, nil
	}
	for w, p := range personal.Items {
		shared.Items[w] = p
	}
	return shared, nil
}

// personalMetaStore 适配 internal/words.MetaStore，把录生词的词性写进个人目录。
type personalMetaStore struct{ st *Storage }

func (p personalMetaStore) DownloadWordMeta(ctx context.Context) (*WordMeta, error) {
	return p.st.DownloadPersonalWordMeta(ctx)
}

func (p personalMetaStore) UploadWordMeta(ctx context.Context, m *WordMeta) error {
	return p.st.UploadPersonalWordMeta(ctx, m)
}
