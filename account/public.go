package account

import (
	"encoding/json"
	"mu/internal/api"
	"mu/internal/auth"
	"mu/internal/user"
)

func PublicOperations() []api.Operation {
	return []api.Operation{{Workspace: true, Name: "account_profile", Description: "Read your profile name, status and timezone.", Handle: func(owner string, _ json.RawMessage) (any, error) {
		acc, err := auth.GetAccount(owner)
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": acc.Name, "status": user.Status(owner), "timezone": acc.Zone}, nil
	}}}
}
