package modbot

import (
	"fmt"
	"strings"

	"mu/internal/flag"
)

// PrivateReply runs only for a private, authenticated conversation. It
// projects decisions already notified to this owner. The model never sees
// the queue and a question never submits an appeal.
func PrivateReply(owner, question, mailRefs string) string {
	const unavailable = "I couldn't match that notice to a current decision on your account. Open the original notice to check its status."
	if owner == "" {
		return unavailable
	}
	_, rows, err := Snapshot()
	if err != nil {
		return "I couldn't check your notices right now. Please try again later."
	}
	q := strings.ToLower(question)
	disputed := strings.Contains(q, "didn't") || strings.Contains(q, "didn’t") || strings.Contains(q, "haven't") || strings.Contains(q, "never posted") || strings.Contains(q, "wasn't me") || strings.Contains(q, "not mine")
	var choices []string
	var labels []string
	var selected []string
	refs := strings.Fields(mailRefs)
	explicit := false
	words := strings.Fields(strings.ToLower(question))
	for i, word := range words {
		words[i] = strings.Trim(word, ".,:;!?()[]#\"")
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Owner != owner || r.NoticeStatus != "sent" {
			continue
		}
		match := false
		for _, ref := range refs {
			if ref == noticeMessageID(r) || ref == r.HiddenRef {
				match = true
			}
		}
		if len(refs) == 0 {
			for _, word := range words {
				if word != "" && word == strings.ToLower(r.ID) {
					match = true
				}
			}
		}
		explicit = explicit || match
		if len(refs) != 0 && !match {
			continue
		}
		pending := r.Status == "manual" && r.Appealed
		restored := r.Status == "cleared" && r.Notice == noticeRestored
		if !pending && !restored && r.Status != "hidden" {
			continue
		}
		c, ok := current(r)
		if !ok || flag.IsHidden(r.Kind, r.ID) == restored {
			continue
		}
		label := fmt.Sprintf("Your %s (reference %s)", r.Kind, r.ID)
		answer := label + " is hidden from public view. It hasn't been deleted."
		switch r.Verdict {
		case "LOW_QUALITY":
			answer += " It was flagged as low quality. That category is for meaningless content. The decision doesn't include a more specific explanation."
		case "SPAM":
			answer += " It was flagged as spam."
		case "HARMFUL":
			answer += " It was flagged as harmful under the community guidelines."
		case "COMMUNITY_REPORTS":
			answer += " It was hidden following community reports."
		default:
			answer += " The recorded reason is an operator review."
		}
		switch {
		case restored:
			answer = label + " was restored after review."
		case pending:
			answer += " You've already requested a human review. It's waiting for an operator."
		default:
			answer += "\n\nTo appeal, open this link and choose Request human review. No appeal has been submitted yet.\n" + appealLink(r.Key)
		}
		if disputed && !restored {
			answer = label + " is linked to this account. That alone doesn't tell me who submitted it. If you don't recognise it, ask an operator to check the attribution." + articleDetails(c)
			if pending {
				answer += "\n\nA human review is already pending."
			} else {
				answer += "\n\nRequest human review here.\n" + appealLink(r.Key)
			}
		} else {
			answer += articleDetails(c)
		}
		if match {
			selected = append(selected, answer)
		}
		if !restored && len(choices) < 4 {
			choices = append(choices, answer)
			labels = append(labels, label+articleDetails(c))
		}
	}
	if explicit || len(refs) != 0 {
		if len(selected) == 1 {
			return selected[0]
		}
		return unavailable
	}
	if len(choices) == 0 {
		return "I couldn't find any current hidden items with a notice on your account. If you received one, reply in that Inbox conversation."
	}
	if len(choices) == 1 {
		return choices[0]
	}
	return "Which item do you mean? You can reply with its reference.\n\n" + strings.Join(labels, "\n\n")
}

// General policy questions still use the tool-free guidelines agent.
func AboutNotice(text string) bool {
	text = strings.ToLower(text)
	for _, term := range []string{"my post", "my comment", "my app", "not mine", "didn’t post", "never posted", "wasn't me", "hidden", "hide", "removed", "appeal", "human review", "myself", "notice", "reference", "restore", "taken down", "flagged", "didn't post", "haven't posted"} {
		if strings.Contains(text, term) {
			return true
		}
	}
	return len(strings.Fields(text)) == 1 && strings.ContainsAny(text, "0123456789")
}
