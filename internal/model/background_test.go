package model

import "testing"

func TestOnlyHomeBriefIsRestored(t *testing.T) {
	if err := checkBackground("brief"); err != nil {
		t.Fatal(err)
	}
	for _, caller := range []string{"article-summary", "news-sentiment", "topic-generation", "auto-tag-post"} {
		if err := checkBackground(caller); err == nil {
			t.Errorf("%s must remain disabled", caller)
		}
	}
	if BackgroundEnabled() {
		t.Fatal("blanket background processing must stay disabled")
	}
}

func TestBlogGenerationEnabledSeparately(t *testing.T) {
	t.Setenv("BLOG_DIGESTS", "on")
	for _, caller := range []string{"daily-digest", "opinion-generate"} {
		if err := checkBackground(caller); err != nil {
			t.Fatal(err)
		}
	}
	if BackgroundEnabled() {
		t.Fatal("unrelated background enabled")
	}
}

func TestBlogGenerationCanBeDisabled(t *testing.T) {
	t.Setenv("BLOG_DIGESTS", "off")
	for _, caller := range []string{"daily-digest", "opinion-generate"} {
		if checkBackground(caller) == nil {
			t.Errorf("%s enabled", caller)
		}
	}
}

func TestSocialEditorialSwitch(t *testing.T) {
	t.Setenv("MU_DOMAIN", "example.test")
	t.Setenv("SOCIAL_UPDATES", "")
	if SocialEnabled() {
		t.Fatal("self-hosted must opt in")
	}
	t.Setenv("MU_DOMAIN", "micro.mu")
	if !SocialEnabled() {
		t.Fatal("hosted editorial updates should be enabled")
	}
	t.Setenv("SOCIAL_UPDATES", "off")
	if checkBackground("social-update") == nil || checkBackground("social-update-review") == nil {
		t.Fatal("disabled editor still calls model")
	}
	t.Setenv("SOCIAL_UPDATES", "on")
	if checkBackground("social-update") != nil || BackgroundEnabled() {
		t.Fatal("social must not activate unrelated background agents")
	}
}

func TestModbotDedicatedBackgroundSwitch(t *testing.T) {
	t.Setenv("MODBOT_ENABLED", "off")
	if checkBackground("modbot") == nil {
		t.Fatal("disabled Modbot permitted")
	}
	t.Setenv("MODBOT_ENABLED", "on")
	if checkBackground("modbot") != nil || BackgroundEnabled() {
		t.Fatal("Modbot should not enable other background producers")
	}
}
