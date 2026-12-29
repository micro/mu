package inbox

import (
	"encoding/json"
	"mu/internal/group"
	"mu/internal/thread"
	pb "mu/proto/assistant/v1"
	"strings"
	"testing"
	"time"
)

func TestInboxActionsShareMembershipAndReviewTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "context-owner"
	const member = "context-member"
	g, err := group.Create(owner, "Shared work", false)
	if err != nil {
		t.Fatal(err)
	}
	room, err := group.SaveConversation(g.ID, owner, "", "Weekend", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"invite", "accept"} {
		actor, target := owner, member
		if op == "accept" {
			actor, target = member, ""
		}
		if err := group.Change(g.ID, actor, op, target, ""); err != nil {
			t.Fatal(err)
		}
	}
	first := time.Now().UTC()
	group.NoteMessage(g.ID, room.ID, first)
	call := func(name string, args string) string {
		for _, op := range PublicOperations() {
			if op.Name == name {
				v, err := op.Handle(member, json.RawMessage(args))
				if err != nil {
					t.Fatal(err)
				}
				data, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
		}
		t.Fatal(name)
		return ""
	}
	args := "{\"id\":\"" + room.ID + "\"}"
	for k, v := range map[string]string{"inbox_list": "{}", "inbox_unread": "{}", "inbox_read": args} {
		if got := call(k, v); !strings.Contains(got, room.ID) {
			t.Fatal(k, got)
		}
	}
	items := clientItems(member, "unread", 0)
	if len(items) != 1 || items[0].Id != room.ID {
		t.Fatal(items)
	}
	group.NoteMessage(g.ID, room.ID, first.Add(time.Nanosecond))
	if state, err := MarkReviewed(member, room.ID, first); err != nil || !state.Unread {
		t.Fatal(state, err)
	}
	if _, err := inboxCall(nil, nil, member, "", &pb.MarkInboxReadRequest{Id: room.ID}); err != nil {
		t.Fatal(err)
	}
	if len(UnreadRows(member)) != 0 || len(UnreadRows(owner)) != 1 {
		t.Fatal("read state crossed accounts")
	}
	if err := group.Change(g.ID, owner, "remove", member, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := read(member, room.ID, 1); err == nil {
		t.Fatal("stale access")
	}
	if _, err := setRead(member, room.ID, true, time.Now()); err == nil {
		t.Fatal("stale action")
	}
}
func TestInboxActionHidesHeld(t *testing.T) {
	const owner = "held-context"
	row := thread.Open(owner, "mail", "held")
	thread.Hold(owner, row.ID)
	if _, _, err := read(owner, row.ID, 1); err == nil {
		t.Fatal("read held item")
	}
	if _, err := setRead(owner, row.ID, true, time.Now()); err == nil {
		t.Fatal("changed held item")
	}
}
