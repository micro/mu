package server

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"mu/account"
	"mu/agent"
	"mu/internal/alerts"
	"mu/internal/blob"
	"mu/internal/bookmarks"
	internalfiles "mu/internal/files"
	"mu/internal/market"
	internalnotes "mu/internal/notes"
	"mu/internal/thread"
	"mu/internal/user"
	"mu/internal/userdb"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/chat"
	"mu/service/mail"
	"mu/service/notify"
	"mu/service/social"
	"mu/x402/billing"
)

// accountExportSources is the explicit portability inventory for data that
// lives outside Account. Keeping the composition here lets each service remain
// independent while making omissions visible beside the route that exports it.
func accountExportSources() []account.ExportSource {
	return []account.ExportSource{
		exportWorkspaceRecords,
		account.ExportJSON("workspace/notes.json", func(owner string) (any, error) {
			return internalnotes.All(owner), nil
		}),
		account.ExportJSON("workspace/saved.json", exportSavedItems),
		account.ExportJSON("workspace/alerts.json", func(owner string) (any, error) {
			return alerts.List(owner)
		}),
		account.ExportJSON("workspace/notifications.json", func(owner string) (any, error) {
			return notify.History(owner, 0), nil
		}),
		account.ExportJSON("account/status.json", func(owner string) (any, error) {
			return map[string]string{"status": user.Status(owner)}, nil
		}),
		account.ExportJSON("workspace/conversations.json", func(owner string) (any, error) {
			return thread.Export(owner), nil
		}),
		account.ExportJSON("workspace/agent-runs.json", func(owner string) (any, error) {
			return agent.ExportFlows(owner)
		}),
		account.ExportJSON("workspace/mail.json", func(owner string) (any, error) {
			return mail.ExportMessages(owner), nil
		}),
		account.ExportJSON("workspace/chat.json", func(owner string) (any, error) {
			return chat.Everything(owner, 0), nil
		}),
		account.ExportJSON("workspace/apps.json", func(owner string) (any, error) {
			return apps.ExportOwnedBy(owner)
		}),
		exportAppStores,
		account.ExportJSON("workspace/blog.json", func(owner string) (any, error) {
			return blog.PostsOwnedByID(owner), nil
		}),
		account.ExportJSON("workspace/social.json", func(owner string) (any, error) {
			return social.ByAuthor(owner), nil
		}),
		account.ExportJSON("account/transactions.json", func(owner string) (any, error) {
			return billing.Transactions(owner, 1000000), nil
		}),
		account.ExportJSON("account/balance.json", func(owner string) (any, error) {
			return map[string]any{"credits": billing.Balance(owner), "plan": billing.Tier(owner), "monthly": billing.Monthly(owner)}, nil
		}),
		account.ExportJSON("account/purchases.json", func(owner string) (any, error) {
			return market.Purchases(owner)
		}),
		account.ExportJSON("account/sales.json", func(owner string) (any, error) {
			return market.Sales(owner)
		}),
		exportPurchaseOriginals,
		exportFileBytes,
		exportImageBytes,
	}
}

func exportSavedItems(owner string) (any, error) {
	var out []bookmarks.Item
	for offset := 0; ; {
		items, total, err := bookmarks.List(owner, "", "", offset, 100)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		offset += len(items)
		if offset >= total || len(items) == 0 {
			return out, nil
		}
	}
}

func exportPurchaseOriginals(owner string, emit func(account.ExportFile) error) error {
	purchases, err := market.Purchases(owner)
	if err != nil {
		return err
	}
	for _, purchase := range purchases {
		content, err := market.Original(owner, purchase.ID)
		if err != nil {
			return err
		}
		if err := emit(account.ExportFile{Path: "purchases/" + purchase.ID + ".html", Data: []byte(content)}); err != nil {
			return err
		}
	}
	return nil
}

func exportFileBytes(owner string, emit func(account.ExportFile) error) error {
	index, err := internalfiles.Export(owner, func(metadata *internalfiles.File, content []byte) error {
		name := filepath.Base(strings.TrimSpace(metadata.Name))
		name = strings.ReplaceAll(name, `\`, "-")
		if name == "" || name == "." {
			name = "file"
		}
		if err := emit(account.ExportFile{Path: "files/" + metadata.ID + "/" + name, Data: content}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	content, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	return emit(account.ExportFile{Path: "files/index.json", Data: append(content, '\n')})
}

func exportAppStores(owner string, emit func(account.ExportFile) error) error {
	return apps.ExportStores(owner, func(slug string, store map[string]interface{}) error {
		sanitized, _ := exportRecordValue(store).(map[string]interface{})
		return emit(account.ExportJSONFile("workspace/app-storage/"+slug+".json", sanitized))
	})
}

func exportImageBytes(owner string, emit func(account.ExportFile) error) error {
	return forEachWorkspaceCollection(owner, func(collection userdb.ExportCollection) error {
		if collection.Namespace != "images" {
			return nil
		}
		for _, record := range collection.Records {
			key, _ := record.Data["file"].(string)
			prefix := "images/gen/" + record.ID
			if key == "" || !strings.HasPrefix(key, prefix) || strings.Contains(strings.TrimPrefix(key, prefix), "/") {
				continue
			}
			content, err := blob.Get(key)
			if err != nil {
				return fmt.Errorf("image %s is missing its contents", record.ID)
			}
			ext := strings.ToLower(filepath.Ext(key))
			switch ext {
			case ".png", ".jpg", ".jpeg", ".gif", ".webp":
			default:
				ext = ".bin"
			}
			if err := emit(account.ExportFile{Path: "images/" + record.ID + ext, Data: content}); err != nil {
				return err
			}
		}
		return nil
	})
}

func exportWorkspaceRecords(owner string, emit func(account.ExportFile) error) error {
	return forEachWorkspaceCollection(owner, func(collection userdb.ExportCollection) error {
		name := "workspace/records/" + collection.Namespace + "/" + collection.Collection + ".json"
		return emit(account.ExportJSONFile(name, collection))
	})
}

func forEachWorkspaceCollection(owner string, visit func(userdb.ExportCollection) error) error {
	return userdb.ExportOwnerEach(owner, func(collection userdb.ExportCollection) error {
		// A live phone verification code is an authentication challenge, not
		// workspace content. Verified numbers and the audit trail remain included.
		if collection.Namespace == "sms" && collection.Collection == "codes" {
			return nil
		}
		for i := range collection.Records {
			collection.Records[i].Data = exportRecordData(collection.Records[i].Data)
		}
		return visit(collection)
	})
}

func exportRecordData(in map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(in))
	for key, value := range in {
		normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
		switch normalized {
		case "password", "passwd", "secret", "paysecret", "clientsecret", "apikey", "accesstoken", "refreshtoken", "authorization", "privatekey", "credential":
			out[key] = "[EXCLUDED]"
			continue
		}
		out[key] = exportRecordValue(value)
	}
	return out
}

func exportRecordValue(value interface{}) interface{} {
	switch nested := value.(type) {
	case map[string]interface{}:
		return exportRecordData(nested)
	case []interface{}:
		copy := make([]interface{}, len(nested))
		for i, item := range nested {
			copy[i] = exportRecordValue(item)
		}
		return copy
	default:
		return value
	}
}
