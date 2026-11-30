package planconfig

import "testing"

func TestBuiltinPlanConfigWeakQuota(t *testing.T) {
	b := BuiltinPlanConfig()
	if b.SentenceReviewWeakQuota == nil || *b.SentenceReviewWeakQuota != DefaultWeakReviewQuota {
		t.Fatalf("内置弱词名额应为 %d，得到 %v", DefaultWeakReviewQuota, b.SentenceReviewWeakQuota)
	}
	if DefaultWeakReviewQuota < 5 || DefaultWeakReviewQuota > 15 {
		t.Fatalf("老师定的区间是 5~15 句，内置默认 %d 越界", DefaultWeakReviewQuota)
	}
}

func TestPlanWeakReviewQuotaBounds(t *testing.T) {
	zero, eight, neg, over := 0, 8, -1, MaxPlanCount+1
	cases := []struct {
		name string
		v    *int
		want int
	}{
		{"没配(nil)", nil, DefaultWeakReviewQuota},
		{"0 有意关掉", &zero, 0},
		{"8 正常", &eight, 8},
		{"-1 越界", &neg, DefaultWeakReviewQuota},
		{"超上限越界", &over, DefaultWeakReviewQuota},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := PlanWeakReviewQuota(PlanConfig{SentenceReviewWeakQuota: c.v})
			if got != c.want {
				t.Fatalf("PlanWeakReviewQuota = %d, want %d", got, c.want)
			}
		})
	}
}

func TestValidWeakReviewQuota(t *testing.T) {
	zero, ok, neg, over := 0, MaxPlanCount, -1, MaxPlanCount+1
	cases := []struct {
		name string
		v    *int
		want bool
	}{
		{"nil 合法", nil, true},
		{"0 合法（关掉）", &zero, true},
		{"上限合法", &ok, true},
		{"负数非法", &neg, false},
		{"超上限非法", &over, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ValidWeakReviewQuota(PlanConfig{SentenceReviewWeakQuota: c.v})
			if got != c.want {
				t.Fatalf("ValidWeakReviewQuota = %v, want %v", got, c.want)
			}
		})
	}
}

// 配坏整个配置要整体回退内置，不能只把弱词名额悄悄改回默认值而留下别的坏值。
func TestChoosePlanConfigRejectsBadWeakQuota(t *testing.T) {
	bad := -1
	cos := PlanConfig{
		SentenceBaseCount:       20,
		SentenceReviewCount:     20,
		SentenceReviewWeakQuota: &bad,
	}
	got, source := ChoosePlanConfig(cos, nil)
	if source != "builtin" {
		t.Fatalf("配坏了应回退 builtin，得到 %q", source)
	}
	if PlanWeakReviewQuota(got) != DefaultWeakReviewQuota {
		t.Fatalf("回退后弱词名额应为内置默认，得到 %d", PlanWeakReviewQuota(got))
	}

	zero := 0
	cos.SentenceReviewWeakQuota = &zero
	got, source = ChoosePlanConfig(cos, nil)
	if source != "cos" || PlanWeakReviewQuota(got) != 0 {
		t.Fatalf("显式 0 是「有意关掉」，不该判坏：source=%s quota=%d",
			source, PlanWeakReviewQuota(got))
	}
}
