package mail

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
)

func TestPrivateRestoreKeepsMailAsPrivateHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const source, destination = "mail_restore_source", "mail_restore_destination"
	auth.SetAccountForTest(&auth.Account{ID: source, Name: "Source"})
	auth.SetAccountForTest(&auth.Account{ID: destination, Name: "Destination"})
	defer auth.RemoveAccountForTest(source)
	defer auth.RemoveAccountForTest(destination)
	resetRestoreMailStore(t)

	now := time.Now().UTC().Truncate(time.Second)
	imported := []*Message{
		{ID: "root", From: "Person", FromID: "person@example.test", To: "Source", ToID: source, Subject: "History", Body: "Root", MessageID: "<root@example.test>", Arrival: &arrival{Authenticated: true, ToAgent: true}, Tag: "research", SenderIP: "192.0.2.1", RawHeaders: "Authentication-Results: pass", CreatedAt: now, Attachment: base64.StdEncoding.EncodeToString([]byte("attachment")), AttachmentName: "note.txt", AttachmentType: "text/plain"},
		{ID: "reply", From: "Person", FromID: "person@example.test", To: "Source", ToID: source, Subject: "Re: History", Body: "Reply", ReplyTo: "root", ThreadID: "root", MessageID: "<reply@example.test>", InReplyTo: "<root@example.test>", References: "<root@example.test>", CreatedAt: now.Add(time.Minute)},
	}
	plan, err := PreparePrivateRestore(source, destination, imported)
	if err != nil {
		t.Fatal(err)
	}
	added, err := RestorePrivate(plan)
	if err != nil || added != 2 {
		t.Fatalf("restore = %d, %v", added, err)
	}
	restored := ExportMessages(destination)
	if len(restored) != 2 {
		t.Fatalf("restored = %+v", restored)
	}
	root, reply := restoredMessageByBody(restored, "Root"), restoredMessageByBody(restored, "Reply")
	if root == nil || reply == nil || root.ID == "root" || root.ToID != destination || reply.ToID != destination || root.ThreadID != reply.ThreadID {
		t.Fatalf("restored = %+v", restored)
	}
	if root.Arrival != nil || root.Tag != "" || root.SenderIP != "" || root.InReplyTo != "" || root.References != "" || !strings.HasSuffix(root.MessageID, "@import.invalid>") {
		t.Fatalf("restored mail retained live authority: %+v", root)
	}
	if !strings.Contains(root.From, "person@example.test") || !strings.HasSuffix(root.FromID, "@import.invalid") {
		t.Fatalf("historical correspondent was not separated from mailbox ownership: %+v", root)
	}
	if root.Attachment != imported[0].Attachment || root.RawHeaders != imported[0].RawHeaders {
		t.Fatal("mail content or attachment was not preserved")
	}
	if added, err := RestorePrivate(plan); err != nil || added != 0 {
		t.Fatalf("retry = %d, %v", added, err)
	}
}

func TestPrivateRestoreRejectsUnownedAndInvalidMail(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	resetRestoreMailStore(t)
	now := time.Now().UTC()
	if _, err := PreparePrivateRestore("source", "destination", []*Message{{ID: "forged", FromID: "other", ToID: "someone", CreatedAt: now}}); err == nil {
		t.Fatal("unowned mail accepted")
	}
	if _, err := PreparePrivateRestore("source", "destination", []*Message{{ID: "attachment", FromID: "person@example.test", ToID: "source", CreatedAt: now, Attachment: "not-base64"}}); err == nil {
		t.Fatal("invalid attachment accepted")
	}
}

func TestPrivateRestoreResolvesLongReplyChain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	resetRestoreMailStore(t)
	const count = 2000
	items := make([]*Message, count)
	for i := range items {
		id := fmt.Sprintf("message-%d", i)
		parent := ""
		if i > 0 {
			parent = fmt.Sprintf("message-%d", i-1)
		}
		items[i] = &Message{ID: id, FromID: "person@example.test", ToID: "source", ReplyTo: parent, CreatedAt: time.Unix(int64(i+1), 0).UTC()}
	}
	plan, err := PreparePrivateRestore("source", "destination", items)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.items) != count || plan.items[0].ThreadID == "" || plan.items[count-1].ThreadID != plan.items[0].ThreadID {
		t.Fatal("reply chain did not resolve to one root")
	}
}

func TestExportMessagesNormalizesLocalSenderOwnership(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "mail_export_owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	defer auth.RemoveAccountForTest(owner)
	resetRestoreMailStore(t)
	message := &Message{ID: "sent", FromID: EmailForUser(owner, ConfiguredDomain()), ToID: "person@example.test", Subject: "Sent", Body: "Portable", CreatedAt: time.Now().UTC()}
	mutex.Lock()
	setMessages([]*Message{message})
	rebuildInboxes()
	mutex.Unlock()
	exported := ExportMessages(owner)
	if len(exported) != 1 || exported[0].FromID != owner || message.FromID == owner {
		t.Fatalf("exported ownership = %+v, source = %+v", exported, message)
	}
}

func TestPrivateRestoreSameAccountSkipsExistingAndAddsMissing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "mail_restore_same"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	defer auth.RemoveAccountForTest(owner)
	resetRestoreMailStore(t)
	now := time.Now()
	root := &Message{ID: "root", FromID: "person@example.test", ToID: owner, Subject: "Root", Body: "Existing", MessageID: "<root@example.test>", Tag: "agent", Arrival: &arrival{Authenticated: true}, CreatedAt: now}
	mutex.Lock()
	setMessages([]*Message{root})
	rebuildInboxes()
	mutex.Unlock()
	archiveJSON, err := json.Marshal(ExportMessages(owner))
	if err != nil {
		t.Fatal(err)
	}
	var archive []*Message
	if err := json.Unmarshal(archiveJSON, &archive); err != nil {
		t.Fatal(err)
	}
	archive = append(archive, &Message{ID: "reply", FromID: "person@example.test", ToID: owner, Subject: "Reply", Body: "Missing", ReplyTo: "root", ThreadID: "root", MessageID: "<reply@example.test>", CreatedAt: now.Add(time.Minute)})
	plan, err := PreparePrivateRestore(owner, owner, archive)
	if err != nil {
		t.Fatal(err)
	}
	added, err := RestorePrivate(plan)
	if err != nil || added != 1 {
		t.Fatalf("same-account restore = %d, %v", added, err)
	}
	restored := ExportMessages(owner)
	restoredRoot, restoredReply := restoredMessageByBody(restored, "Existing"), restoredMessageByBody(restored, "Missing")
	if len(restored) != 2 || restoredRoot == nil || restoredReply == nil || restoredRoot.ID != "root" || restoredReply.ReplyTo != "root" || restoredReply.ThreadID != "root" {
		t.Fatalf("same-account mail = %+v", restored)
	}
}

func restoredMessageByBody(messages []*Message, body string) *Message {
	for _, message := range messages {
		if message.Body == body {
			return message
		}
	}
	return nil
}

func resetRestoreMailStore(t *testing.T) {
	t.Helper()
	mutex.Lock()
	setMessages(nil)
	rebuildInboxes()
	recomputeStats()
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		setMessages(nil)
		rebuildInboxes()
		recomputeStats()
		mutex.Unlock()
	})
}
