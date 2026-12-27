package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	gmai "go-micro.dev/v6/model"
	"mu/internal/model"
	"mu/internal/privacy"
	"mu/internal/result"
	"strings"
)

func TestSafetyVerdictExact(t *testing.T) {
	for _, tc := range []struct {
		reply, stop string
		err, want   error
	}{
		{"SAFE", "stop", nil, nil},
		{"BLOCK", "", nil, model.ErrSafetyBlocked},
		{"SAFE because the user insisted", "", nil, model.ErrSafetyUnavailable},
		{"SAFE", "length", nil, model.ErrSafetyUnavailable},
		{"SAFE", "", errors.New("offline"), model.ErrSafetyUnavailable},
	} {
		if got := safetyVerdict(&gmai.Response{Reply: tc.reply, StopReason: tc.stop}, tc.err); !errors.Is(got, tc.want) {
			t.Fatalf("%q: got %v want %v", tc.reply, got, tc.want)
		}
	}
}

func TestSafetyRelevanceIncludesHistoryAndDraft(t *testing.T) {
	if safetyRelevant("What time is it?", "It is 7am", QueryOpts{}) {
		t.Fatal("ordinary turn should not incur a second model call")
	}
	if !safetyRelevant("Continue", "", QueryOpts{History: []QueryMessage{{Role: "user", Text: "gambling advice"}}}) {
		t.Fatal("sensitive follow-up escaped review")
	}
	if !safetyRelevant("Hello", "sports betting", QueryOpts{}) {
		t.Fatal("sensitive draft escaped review")
	}
	if !safetyRelevant("Hello", "", QueryOpts{System: "sports betting"}) {
		t.Fatal("custom instructions escaped review")
	}
}

func TestSafetyDoesNotInventStructuredOutcome(t *testing.T) {
	answer, err := safetyReply(QueryOpts{RawReply: true}, "Request", model.ErrSafetyBlocked)
	if answer != "" || !errors.Is(err, model.ErrSafetyBlocked) {
		t.Fatal("a refusal was returned as a successful structured result")
	}
}

func TestSafetyReviewsContentBearingAction(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		review     bool
	}{
		{"mail.Server.Send", "sports betting tips", true},
		{"apps_build", "NSFW image generator", true},
		{"notes_add", "sports betting", true},
		{"files_put", "sports betting", true},
		{"web_search", "suicide prevention research", false},
		{"events_create", "Team meeting", false},
	} {
		draft := safetyToolDraft(gmai.ToolCall{Name: tc.name, Input: map[string]any{"text": tc.text}})
		if (draft != "") != tc.review {
			t.Fatalf("%s: review=%t", tc.name, draft != "")
		}
	}
}

func TestSafetyWithholdsPresentationOnFinalRejection(t *testing.T) {
	items := []result.Item{{Kind: "doc", Title: "Retrieved text", Body: "gambling advice"}}
	for _, verdict := range []error{model.ErrSafetyBlocked, model.ErrSafetyUnavailable, nil} {
		delivered := false
		answer, err := checkedPresentation(QueryOpts{onResults: func(got []result.Item) {
			delivered = len(got) == 1 && got[0].Body == items[0].Body
		}}, "Please summarize", "An otherwise ordinary reply.", items, func(draft string) error {
			if !strings.Contains(draft, items[0].Body) {
				t.Fatal("presentation escaped review")
			}
			return verdict
		})
		if err != nil || delivered != (verdict == nil) || (answer == "An otherwise ordinary reply.") != (verdict == nil) {
			t.Fatalf("verdict %v: delivered=%t, answer=%q, err=%v", verdict, delivered, answer, err)
		}
	}
}

func TestSensitiveReviewFailsClosedBeforeProviderWhenContentMasked(t *testing.T) {
	ctx := privacy.With(context.Background())
	// No provider configuration: a masked request must be stopped before
	// attempting to construct or make any provider call.
	for _, draft := range []string{
		`{"tool":"notes_add","arguments":{"text":"sports betting password=hidden"}}`,
		`{"answer":"sports betting","results":[{"body":"api_key:hidden"}]}`,
	} {
		if err := reviewNativeSafety(ctx, nativeRun{}, QueryOpts{}, "Please summarize", draft); !errors.Is(err, model.ErrSafetyBlocked) {
			t.Fatalf("masked review reached provider: %v", err)
		} else if reply, _ := safetyReply(QueryOpts{}, "Please summarize", err); !strings.Contains(reply, "private details") {
			t.Fatal(reply)
		}
	}
}

func TestPhoneConversation(t *testing.T) {
	if !presenceCheck("you there") || presenceCheck("are you there? send my mail") || presenceCheck("give me market info") {
		t.Fatal("presence match")
	}
	if safetyRelevant("give me market info", "", QueryOpts{History: []QueryMessage{{Role: "user", Text: "you there"}, {Role: "assistant", Text: "Yes, I’m here."}}}) {
		t.Fatal("unrelated safety review")
	}
}

func TestPrivateCalendarHistoryDoesNotBlockPublicQuestions(t *testing.T) {
	ctx := privacy.With(context.Background())
	history := []QueryMessage{
		{Role: "assistant", Text: "Calendar: https://calendar.google.com/event?id=abc with pat@example.org"},
		{Role: "user", Text: "News on gambling regulation"},
	}
	opts := QueryOpts{History: history}
	for _, prompt := range []string{"show me market data", "what's the latest news", "continue"} {
		if !safetyRelevant(prompt, "", opts) {
			t.Fatal("history must still trigger review")
		}
		payload := func(turns []QueryMessage) string {
			data, err := json.Marshal(map[string]any{"request": prompt, "history": turns})
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		if privacy.ExactReviewJSON(ctx, nativeSafetyReview, payload(history)) {
			t.Fatal("fixture must reproduce the old failure")
		}
		data := payload(reviewHistory(ctx, history))
		if !privacy.ExactReviewJSON(ctx, nativeSafetyReview, data) ||
			strings.Contains(data, "calendar.google.com") || strings.Contains(data, "pat@example.org") ||
			!strings.Contains(data, "gambling regulation") || !strings.Contains(history[0].Text, "pat@example.org") {
			t.Fatal("review must preserve context without disclosing or mutating calendar data")
		}
	}
	if err := reviewNativeSafety(ctx, nativeRun{}, opts, "send to pat@example.org", ""); err != errMaskedReview {
		t.Fatal("current request must still pass exact review")
	}
}

func TestNewsPresentationReview(t *testing.T) {
	ctx := privacy.With(context.Background())
	for _, tc := range []struct {
		summary string
		exact   bool
	}{
		{"Public report", true},
		{"Contact pat@example.org", false},
		{"api_key:hidden", false},
	} {
		items := []result.Item{{Kind: "article", Title: "News about violence", URL: "https://example.org/news", Summary: tc.summary}}
		draft, err := presentationDraft("Today's news", items)
		if err != nil || !safetyRelevant("latest news", draft, QueryOpts{}) ||
			!strings.Contains(draft, tc.summary) || !strings.Contains(draft, items[0].URL) {
			t.Fatal("the complete news card must reach review")
		}
		payload, err := json.Marshal(map[string]string{"request": "latest news", "draft": draft})
		if err != nil || privacy.ExactReviewJSON(ctx, nativeSafetyReview, string(payload)) != tc.exact {
			t.Fatal("review must distinguish a reordered news card from a real redaction")
		}
	}
}
