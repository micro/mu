package model

import "testing"

func TestAtlasBackgroundFlash(t *testing.T) {
	for _, m := range []string{ModelDeepSeekPro, "deepseek-ai/deepseek-v4-flash", "deepseek-ai/deepseek-v4.1-flash-custom"} {
		t.Setenv("ATLAS_MODEL", m)
		want := ModelDeepSeekFlash
		if m == "deepseek-ai/deepseek-v4.1-flash-custom" {
			want = m
		}
		if got := PreferredModel(ProviderAtlasCloud, true); got != want || got == "deepseek-ai/deepseek-v4-flash" {
			t.Errorf("background model %q for %q", got, m)
		}
	}
}
