package agent

import (
	"errors"
	"testing"

	gmai "go-micro.dev/v6/model"
	"mu/internal/model"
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
		{"web_search", "suicide prevention research", false},
		{"events_create", "Team meeting", false},
	} {
		draft := safetyToolDraft(gmai.ToolCall{Name: tc.name, Input: map[string]any{"text": tc.text}})
		if (draft != "") != tc.review {
			t.Fatalf("%s: review=%t", tc.name, draft != "")
		}
	}
}
