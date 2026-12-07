package mail

import (
	"mu/internal/auth"
	"strings"
	"testing"
)

func TestWelcomeDoesNotPromiseAnUnconfiguredAssistant(t *testing.T) {
	auth.SetAccountForTest(&auth.Account{ID: "welcome_check", Admin: true})
	defer auth.RemoveAccountForTest("welcome_check")
	body := welcomeBodyWithModel("welcome_check", "", false)
	if !strings.Contains(body, "needs an AI provider") || !strings.Contains(body, "/admin/config") || strings.Contains(body, "Reply here") {
		t.Fatal("misleading unconfigured welcome")
	}
	body = welcomeBodyWithModel("ordinary_member", "", false)
	if strings.Contains(body, "/admin/config") || !strings.Contains(body, "server operator") {
		t.Fatal("member sent to inaccessible setup")
	}
	body = welcomeBodyWithModel("welcome_check", "", true)
	if !strings.Contains(body, "Reply here") || !strings.Contains(body, "may use credits") || strings.Contains(body, "Talking to me is free") {
		t.Fatal("configured welcome omitted expectations")
	}
}
