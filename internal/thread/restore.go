package thread

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"mu/internal/data"
	"mu/internal/result"
)

const (
	maxRestoreThreads  = 2000
	maxRestoreMessages = 100000
)

var restoreID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// PrivateRestorePlan is a checked, destination-bound conversation import.
// The archive remains data rather than authority: live agent, workflow,
// attachment and service-source pointers are removed while the transcript,
// client, addresses, message references and participants remain as history.
type PrivateRestorePlan struct {
	owner string
	items []ExportThread
}

// PreparePrivateRestore validates exported conversations and remaps colliding
// thread and message IDs deterministically. IDs remain portable on a fresh
// server and retries remain stable after a same-server source is deleted.
func PreparePrivateRestore(destination string, imported []ExportThread) (*PrivateRestorePlan, error) {
	ensure()
	if destination == "" {
		return nil, fmt.Errorf("authentication required")
	}
	mu.RLock()
	defer mu.RUnlock()
	items, err := normalizePrivateRestoreLocked(destination, imported)
	if err != nil {
		return nil, err
	}
	if _, err := planPrivateRestoreLocked(destination, items); err != nil {
		return nil, err
	}
	return &PrivateRestorePlan{owner: destination, items: items}, nil
}

// ValidatePrivateRestore repeats conflict and quota checks without changing
// the transcript store.
func ValidatePrivateRestore(plan *PrivateRestorePlan) error {
	if plan == nil || plan.owner == "" {
		return fmt.Errorf("conversation restore plan is required")
	}
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	_, err := planPrivateRestoreLocked(plan.owner, plan.items)
	return err
}

// RestorePrivate atomically persists and installs the new conversations. The
// normal delayed flusher is serialized with this operation so a stale snapshot
// cannot overwrite the restore after it commits.
func RestorePrivate(plan *PrivateRestorePlan) (int, error) {
	if plan == nil || plan.owner == "" {
		return 0, fmt.Errorf("conversation restore plan is required")
	}
	ensure()
	writeMu.Lock()
	defer writeMu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	added, err := planPrivateRestoreLocked(plan.owner, plan.items)
	if err != nil || len(added) == 0 {
		return len(added), err
	}

	var stored struct {
		Threads  []Thread  `json:"threads"`
		Messages []Message `json:"messages"`
	}
	stored.Threads = make([]Thread, 0, len(threads)+len(added))
	for _, current := range threads {
		stored.Threads = append(stored.Threads, cloneThread(*current))
	}
	for _, item := range added {
		stored.Threads = append(stored.Threads, cloneThread(item.Thread))
	}
	stored.Messages = make([]Message, 0)
	for _, current := range messages {
		for _, message := range current {
			stored.Messages = append(stored.Messages, cloneMessage(*message))
		}
	}
	for _, item := range added {
		for _, message := range item.Messages {
			stored.Messages = append(stored.Messages, cloneMessage(message))
		}
	}
	sort.Slice(stored.Threads, func(i, j int) bool { return stored.Threads[i].ID < stored.Threads[j].ID })
	sort.SliceStable(stored.Messages, func(i, j int) bool {
		if stored.Messages[i].Thread == stored.Messages[j].Thread {
			if stored.Messages[i].At.Equal(stored.Messages[j].At) {
				return stored.Messages[i].ID < stored.Messages[j].ID
			}
			return stored.Messages[i].At.Before(stored.Messages[j].At)
		}
		return stored.Messages[i].Thread < stored.Messages[j].Thread
	})
	if err := data.SaveJSON("threads.json", stored); err != nil {
		return 0, err
	}
	for _, item := range added {
		threadCopy := cloneThread(item.Thread)
		threads[threadCopy.ID] = &threadCopy
		ownUnlocked(&threadCopy)
		for _, message := range item.Messages {
			messageCopy := cloneMessage(message)
			messages[threadCopy.ID] = append(messages[threadCopy.ID], &messageCopy)
			held[plan.owner]++
		}
	}
	dirty.Store(false)
	return len(added), nil
}

func normalizePrivateRestoreLocked(owner string, imported []ExportThread) ([]ExportThread, error) {
	if len(imported) > maxRestoreThreads {
		return nil, fmt.Errorf("conversation archive exceeds the account limit")
	}
	threadIDs := make(map[string]bool, len(imported))
	mappedThreadIDs := make(map[string]bool, len(imported))
	mapping := make(map[string]string, len(imported))
	for _, item := range imported {
		sourceID := item.Thread.ID
		if !restoreID.MatchString(sourceID) || threadIDs[sourceID] {
			return nil, fmt.Errorf("invalid or duplicate archived conversation ID")
		}
		threadIDs[sourceID] = true
		mapped := stableRestoreID("thread", owner, sourceID)
		if current := threads[mapped]; current != nil && current.Account == owner {
			mapping[sourceID] = mapped
		} else if current := threads[sourceID]; current != nil && current.Account != owner {
			mapping[sourceID] = mapped
		} else {
			mapping[sourceID] = sourceID
		}
		if mappedThreadIDs[mapping[sourceID]] {
			return nil, fmt.Errorf("archived conversations map to the same destination ID")
		}
		mappedThreadIDs[mapping[sourceID]] = true
	}

	ownedMessageIDs := map[string]string{}
	for threadID := range owned[owner] {
		for _, message := range messages[threadID] {
			ownedMessageIDs[message.ID] = threadID
		}
	}
	seenMessages := map[string]bool{}
	mappedMessageIDs := map[string]bool{}
	messageCount := 0
	out := make([]ExportThread, len(imported))
	for i, item := range imported {
		source := item.Thread
		if source.Account == "" || strings.TrimSpace(source.Client) == "" || strings.TrimSpace(source.Key) == "" ||
			source.Started.IsZero() || source.Updated.IsZero() || source.Updated.Before(source.Started) {
			return nil, fmt.Errorf("conversation %q is invalid", source.ID)
		}
		restored := cloneThread(source)
		restored.ID = mapping[source.ID]
		restored.Account = owner
		restored.Imported = true
		restored.Root = false
		// Held is a live delivery gate, not transcript history. Carrying it to
		// another server would expose provider actions for an archived sender.
		restored.Held = false
		restored.Agent = ""
		restored.Attachment = ""
		restored.Evidence = nil
		if source.Canonical != "" {
			mapped, ok := mapping[source.Canonical]
			if !ok || mapped == restored.ID {
				return nil, fmt.Errorf("conversation %q has an invalid canonical link", source.ID)
			}
			restored.Canonical = mapped
		}
		partySeen := map[string]bool{}
		for p := range restored.Parties {
			party := &restored.Parties[p]
			if party.Kind != RolePerson && party.Kind != RoleAgent {
				return nil, fmt.Errorf("conversation %q has an invalid participant", source.ID)
			}
			key := party.Kind + "\x00" + party.Key
			if partySeen[key] {
				return nil, fmt.Errorf("conversation %q has a duplicate participant", source.ID)
			}
			partySeen[key] = true
			party.Agent = ""
			if party.Joined.IsZero() {
				party.Joined = restored.Started
			}
		}

		out[i].Thread = restored
		out[i].Messages = make([]Message, len(item.Messages))
		messageCount += len(item.Messages)
		if messageCount > maxRestoreMessages {
			return nil, fmt.Errorf("conversation archive contains too many messages")
		}
		for j, sourceMessage := range item.Messages {
			if !restoreID.MatchString(sourceMessage.ID) || seenMessages[sourceMessage.ID] ||
				sourceMessage.Thread != source.ID || sourceMessage.Account != source.Account ||
				(sourceMessage.Role != RolePerson && sourceMessage.Role != RoleAgent) ||
				strings.TrimSpace(sourceMessage.Text) == "" || sourceMessage.At.IsZero() {
				return nil, fmt.Errorf("conversation %q has an invalid or duplicate message", source.ID)
			}
			seenMessages[sourceMessage.ID] = true
			messageID := sourceMessage.ID
			stable := stableRestoreID("message", owner, source.ID+"\x00"+sourceMessage.ID)
			if existingThread, exists := ownedMessageIDs[stable]; exists && existingThread == restored.ID {
				messageID = stable
			} else if existingThread, exists := ownedMessageIDs[sourceMessage.ID]; exists && existingThread != restored.ID {
				messageID = stable
			}
			if mappedMessageIDs[messageID] {
				return nil, fmt.Errorf("archived messages map to the same destination ID")
			}
			if existingThread, exists := ownedMessageIDs[messageID]; exists && existingThread != restored.ID {
				return nil, fmt.Errorf("archived message %q conflicts with destination", sourceMessage.ID)
			}
			mappedMessageIDs[messageID] = true
			message := cloneMessage(sourceMessage)
			message.ID = messageID
			message.Thread = restored.ID
			message.Account = owner
			message.Workflow = ""
			message.Source = nil
			message.SourceHTML = ""
			for r := range message.Results {
				message.Results[r].ID = ""
				message.Results[r].URL = ""
			}
			out[i].Messages[j] = message
		}
		sort.SliceStable(out[i].Messages, func(a, b int) bool {
			if out[i].Messages[a].At.Equal(out[i].Messages[b].At) {
				return out[i].Messages[a].ID < out[i].Messages[b].ID
			}
			return out[i].Messages[a].At.Before(out[i].Messages[b].At)
		})
	}
	for _, item := range out {
		seen := map[string]bool{}
		for id := item.Thread.ID; id != ""; {
			if seen[id] {
				return nil, fmt.Errorf("conversation archive contains a canonical cycle")
			}
			seen[id] = true
			next := ""
			for _, candidate := range out {
				if candidate.Thread.ID == id {
					next = candidate.Thread.Canonical
					break
				}
			}
			id = next
		}
	}
	return out, nil
}

func planPrivateRestoreLocked(owner string, imported []ExportThread) ([]ExportThread, error) {
	if len(imported) == 0 {
		return nil, nil
	}
	added := make([]ExportThread, 0, len(imported))
	plannedThreads := make(map[string]bool, len(imported))
	plannedMessages := make(map[string]bool)
	existingMessages := make(map[string]string)
	for threadID := range owned[owner] {
		for _, message := range messages[threadID] {
			existingMessages[message.ID] = threadID
		}
	}
	for _, item := range imported {
		if plannedThreads[item.Thread.ID] {
			return nil, fmt.Errorf("archived conversations map to the same destination ID")
		}
		plannedThreads[item.Thread.ID] = true
		current := threads[item.Thread.ID]
		if current == nil {
			for _, message := range item.Messages {
				if plannedMessages[message.ID] {
					return nil, fmt.Errorf("archived messages map to the same destination ID")
				}
				if _, exists := existingMessages[message.ID]; exists {
					return nil, fmt.Errorf("archived message %q conflicts with destination", message.ID)
				}
				plannedMessages[message.ID] = true
			}
			added = append(added, item)
			continue
		}
		if current.Account != owner || !reflect.DeepEqual(cloneThread(*current), item.Thread) ||
			!reflect.DeepEqual(messageValues(messages[current.ID]), item.Messages) {
			return nil, fmt.Errorf("archived conversation %q conflicts with destination", item.Thread.ID)
		}
	}
	if len(added) == 0 {
		return added, nil
	}
	if len(owned[owner])+len(added) > maxRestoreThreads {
		return nil, fmt.Errorf("destination has too many conversations")
	}
	totalMessages := 0
	for threadID := range owned[owner] {
		totalMessages += len(messages[threadID])
	}
	for _, item := range added {
		totalMessages += len(item.Messages)
	}
	if totalMessages > maxRestoreMessages {
		return nil, fmt.Errorf("destination has too many conversation messages")
	}
	return added, nil
}

func stableRestoreID(kind, owner, source string) string {
	digest := sha256.Sum256([]byte("thread-restore\x00" + kind + "\x00" + owner + "\x00" + source))
	return hex.EncodeToString(digest[:])
}

func cloneThread(source Thread) Thread {
	out := source
	out.Parties = append([]Party(nil), source.Parties...)
	out.Evidence = nil
	return out
}

func cloneMessage(source Message) Message {
	out := source
	if source.Source != nil {
		copy := *source.Source
		out.Source = &copy
	}
	out.Results = make([]result.Item, len(source.Results))
	for i, item := range source.Results {
		out.Results[i] = item
		out.Results[i].Shape = append([]result.Point(nil), item.Shape...)
		out.Results[i].Steps = append([]string(nil), item.Steps...)
	}
	return out
}

func messageValues(source []*Message) []Message {
	out := make([]Message, len(source))
	for i, message := range source {
		out[i] = cloneMessage(*message)
	}
	return out
}
