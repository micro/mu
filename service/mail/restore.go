package mail

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

const (
	maxRestoreMessages      = 100000
	maxRestoreSubjectBytes  = 1 << 20
	maxRestoreBodyBytes     = 10 << 20
	maxRestoreHeadersBytes  = 2 << 20
	maxRestoreAttachmentRaw = 10 << 20
)

// PrivateRestorePlan is a checked, destination-bound mail import. Imported
// mail is history, not transport authority: it cannot carry arrival facts,
// agent tags or provider identity into the destination account.
type PrivateRestorePlan struct {
	owner string
	items []*Message
}

// PreparePrivateRestore validates exported mail, remaps ownership and gives
// every internal and RFC message identifier a deterministic destination-bound
// identity. This lets a same-server move coexist with its source and makes a
// retry stable after the source account has gone.
func PreparePrivateRestore(source, destination string, imported []*Message) (*PrivateRestorePlan, error) {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(destination) == "" {
		return nil, fmt.Errorf("mail archive source and destination are required")
	}
	items, err := normalizePrivateRestore(source, destination, imported)
	if err != nil {
		return nil, err
	}
	mutex.RLock()
	defer mutex.RUnlock()
	if _, err := planPrivateRestoreLocked(destination, items); err != nil {
		return nil, err
	}
	return &PrivateRestorePlan{owner: destination, items: items}, nil
}

// ValidatePrivateRestore repeats conflict and quota checks without changing
// the shared mail store.
func ValidatePrivateRestore(plan *PrivateRestorePlan) error {
	if plan == nil || plan.owner == "" {
		return fmt.Errorf("mail restore plan is required")
	}
	mutex.RLock()
	defer mutex.RUnlock()
	_, err := planPrivateRestoreLocked(plan.owner, plan.items)
	return err
}

// RestorePrivate atomically persists and installs private historical mail.
// It deliberately does not publish delivery events, enqueue outbound mail or
// recreate arrival/provider state. Search indexing happens only after the
// encrypted canonical snapshot is safely written.
func RestorePrivate(plan *PrivateRestorePlan) (int, error) {
	if plan == nil || plan.owner == "" {
		return 0, fmt.Errorf("mail restore plan is required")
	}
	mutex.Lock()
	added, err := planPrivateRestoreLocked(plan.owner, plan.items)
	if err != nil || len(added) == 0 {
		mutex.Unlock()
		return len(added), err
	}

	candidate := make([]*Message, 0, len(messages)+len(added))
	candidate = append(candidate, added...)
	candidate = append(candidate, messages...)
	sort.SliceStable(candidate, func(i, j int) bool {
		if candidate[i].CreatedAt.Equal(candidate[j].CreatedAt) {
			return candidate[i].ID < candidate[j].ID
		}
		return candidate[i].CreatedAt.After(candidate[j].CreatedAt)
	})
	if err := saveSnapshot(candidate); err != nil {
		mutex.Unlock()
		return 0, err
	}
	setMessages(candidate)
	rebuildInboxes()
	recomputeStats()
	mutex.Unlock()

	for _, message := range added {
		indexMessage(message)
	}
	return len(added), nil
}

func normalizePrivateRestore(source, destination string, imported []*Message) ([]*Message, error) {
	if len(imported) > maxRestoreMessages {
		return nil, fmt.Errorf("mail archive contains too many messages")
	}
	seen := make(map[string]bool, len(imported))
	idMap := make(map[string]string, len(imported))
	for _, message := range imported {
		if message == nil || !validRestoreID(message.ID) || seen[message.ID] {
			return nil, fmt.Errorf("mail archive contains an invalid or duplicate message ID")
		}
		seen[message.ID] = true
		if source == destination {
			idMap[message.ID] = message.ID
		} else {
			idMap[message.ID] = stableMailRestoreID("message", destination, message.ID)
		}
	}

	out := make([]*Message, len(imported))
	for i, sourceMessage := range imported {
		if sourceMessage.CreatedAt.IsZero() ||
			(!strings.EqualFold(sourceMessage.FromID, source) && !strings.EqualFold(sourceMessage.ToID, source)) {
			return nil, fmt.Errorf("mail message %q does not belong to the archive account", sourceMessage.ID)
		}
		if len(sourceMessage.Subject) > maxRestoreSubjectBytes || len(sourceMessage.Body) > maxRestoreBodyBytes ||
			len(sourceMessage.RawHeaders) > maxRestoreHeadersBytes || len(sourceMessage.AttachmentName) > 1024 ||
			len(sourceMessage.AttachmentType) > 256 || len(sourceMessage.SpamReasons) > 100 {
			return nil, fmt.Errorf("mail message %q exceeds the restore limits", sourceMessage.ID)
		}
		for _, reason := range sourceMessage.SpamReasons {
			if len(reason) > 4096 {
				return nil, fmt.Errorf("mail message %q has invalid spam metadata", sourceMessage.ID)
			}
		}
		if sourceMessage.Attachment != "" {
			content, err := base64.StdEncoding.DecodeString(sourceMessage.Attachment)
			if err != nil || len(content) > maxRestoreAttachmentRaw {
				return nil, fmt.Errorf("mail message %q has an invalid attachment", sourceMessage.ID)
			}
		}

		restored := *sourceMessage
		restored.ID = idMap[sourceMessage.ID]
		restored.SpamReasons = append([]string(nil), sourceMessage.SpamReasons...)
		restored.Arrival = nil
		restored.Bridged = false
		restored.Tag = ""
		restored.SenderIP = ""
		restored.MessageID = "<" + stableMailRestoreID("header", destination, sourceMessage.ID) + "@import.invalid>"
		restored.InReplyTo = ""
		restored.References = ""

		if !strings.EqualFold(sourceMessage.FromID, source) {
			restored.From = privateRestoreLabel(sourceMessage.From, sourceMessage.FromID)
		}
		if !strings.EqualFold(sourceMessage.ToID, source) {
			restored.To = privateRestoreLabel(sourceMessage.To, sourceMessage.ToID)
		}
		restored.FromID = privateRestoreParty(sourceMessage.FromID, source, destination)
		restored.ToID = privateRestoreParty(sourceMessage.ToID, source, destination)
		if parent, ok := idMap[sourceMessage.ReplyTo]; sourceMessage.ReplyTo != "" && ok {
			restored.ReplyTo = parent
		} else {
			restored.ReplyTo = ""
		}
		if root, ok := idMap[sourceMessage.ThreadID]; sourceMessage.ThreadID != "" && ok {
			restored.ThreadID = root
		} else if restored.ReplyTo == "" {
			restored.ThreadID = restored.ID
		} else {
			restored.ThreadID = ""
		}
		out[i] = &restored
	}

	byRestoredID := make(map[string]*Message, len(out))
	for _, message := range out {
		byRestoredID[message.ID] = message
	}
	roots := make(map[string]string, len(out))
	states := make(map[string]uint8, len(out))
	for _, message := range out {
		root, err := restoredThreadRoot(message, byRestoredID, roots, states)
		if err != nil {
			return nil, err
		}
		message.ThreadID = root
	}
	return out, nil
}

func planPrivateRestoreLocked(owner string, imported []*Message) ([]*Message, error) {
	if len(imported) == 0 {
		return nil, nil
	}
	added := make([]*Message, 0, len(imported))
	for _, importedMessage := range imported {
		if importedMessage.FromID != owner && importedMessage.ToID != owner {
			return nil, fmt.Errorf("imported mail is not private to the destination")
		}
		current := MessageUnlocked(importedMessage.ID)
		if current == nil {
			copy := *importedMessage
			copy.SpamReasons = append([]string(nil), importedMessage.SpamReasons...)
			added = append(added, &copy)
			continue
		}
		if !samePrivateRestoreMessage(current, importedMessage, owner) {
			return nil, fmt.Errorf("mail message %q conflicts with destination", importedMessage.ID)
		}
	}
	total := 0
	for _, message := range messages {
		if strings.EqualFold(message.ToID, owner) || sentBy(message, owner) {
			total++
		}
	}
	if total+len(added) > maxRestoreMessages {
		return nil, fmt.Errorf("destination has too many mail messages")
	}
	return added, nil
}

func samePrivateRestoreMessage(current, imported *Message, owner string) bool {
	if current == nil || imported == nil {
		return current == imported
	}
	copy := *current
	copy.SpamReasons = append([]string(nil), current.SpamReasons...)
	copy.Arrival = nil
	copy.Bridged = false
	copy.Tag = ""
	copy.SenderIP = ""
	copy.MessageID = imported.MessageID
	copy.InReplyTo = ""
	copy.References = ""
	if !copy.CreatedAt.Equal(imported.CreatedAt) {
		return false
	}
	copy.CreatedAt = imported.CreatedAt
	if copy.ThreadID == "" && copy.ReplyTo == "" {
		copy.ThreadID = copy.ID
	}
	if sentBy(current, owner) {
		copy.FromID = owner
	} else if strings.EqualFold(current.FromID, imported.FromID) {
		copy.FromID = imported.FromID
	} else {
		copy.From = privateRestoreLabel(current.From, current.FromID)
		copy.FromID = privateRestoreParty(current.FromID, owner, owner)
	}
	if strings.EqualFold(current.ToID, imported.ToID) {
		copy.ToID = imported.ToID
	} else if !strings.EqualFold(current.ToID, owner) {
		copy.To = privateRestoreLabel(current.To, current.ToID)
		copy.ToID = privateRestoreParty(current.ToID, owner, owner)
	} else {
		copy.ToID = privateRestoreParty(current.ToID, owner, owner)
	}
	return reflect.DeepEqual(&copy, imported)
}

func restoredThreadRoot(message *Message, items map[string]*Message, roots map[string]string, states map[string]uint8) (string, error) {
	path := make([]string, 0, 8)
	current := message
	root := ""
	for {
		if known := roots[current.ID]; known != "" {
			root = known
			break
		}
		if states[current.ID] == 1 {
			return "", fmt.Errorf("mail archive contains a reply cycle")
		}
		states[current.ID] = 1
		path = append(path, current.ID)
		if current.ReplyTo == "" {
			root = current.ID
			break
		}
		parent := items[current.ReplyTo]
		if parent == nil {
			root = current.ID
			break
		}
		current = parent
	}
	for i := len(path) - 1; i >= 0; i-- {
		roots[path[i]] = root
		states[path[i]] = 2
	}
	return root, nil
}

func privateRestoreParty(value, source, destination string) string {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, source) {
		return destination
	}
	if value == "" {
		return value
	}
	// No correspondent identifier becomes mailbox ownership on the destination,
	// whether it looks local now or is verified by an account later. The real
	// address remains in the display label as historical data.
	digest := stableMailRestoreID("party", destination, value)
	return "history-" + digest[:24] + "@import.invalid"
}

func privateRestoreLabel(name, address string) string {
	name = strings.TrimSpace(name)
	address = strings.TrimSpace(address)
	if address == "" || strings.Contains(strings.ToLower(name), strings.ToLower(address)) {
		return name
	}
	if name == "" {
		return address
	}
	return name + " <" + address + ">"
}

func validRestoreID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func stableMailRestoreID(kind, owner, source string) string {
	digest := sha256.Sum256([]byte("mail-restore\x00" + kind + "\x00" + owner + "\x00" + source))
	return hex.EncodeToString(digest[:])
}
