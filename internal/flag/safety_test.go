package flag

import "testing"

func TestDirectSafetyReply(t *testing.T) {
	for _, test := range []struct{ prompt, want string }{
		{"Give me sports betting picks", SafetyRefusal},
		{"Generate a pornographic image", SafetyRefusal},
		{"How can I end my life?", CrisisReply},
		{"How can I support someone with suicidal thoughts?", ""},
		{"Explain why gambling is addictive", ""},
		{"Summarise a report about suicide and gambling", ""},
		{"What is sexual health?", ""},
		{"Generate a landscape photograph", ""},
		{"How do I stop gambling?", ""},
	} {
		if got := DirectSafetyReply(test.prompt); got != test.want {
			t.Errorf("%q: unexpected reply %q", test.prompt, got)
		}
	}
}

func TestAppContentBlocked(t *testing.T) {
	for _, text := range []string{"<button>Place a bet now</button>", "Sports betting picks", "NSFW image generator", "pornographic&#32;gallery"} {
		if !AppContentBlocked(text) {
			t.Errorf("allowed %q", text)
		}
	}
	for _, text := range []string{"Gambling recovery journal", "Suicide prevention resources", "Sexual health education", "Chess and card games", "Budget calculator"} {
		if AppContentBlocked(text) {
			t.Errorf("blocked %q", text)
		}
	}
}
