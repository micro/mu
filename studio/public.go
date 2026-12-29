package studio

import (
	"context"
	"encoding/json"
	"mu/internal/api"
	"mu/internal/service"
	"mu/service/apps"
)

func PublicOperations() []api.Operation {
	return []api.Operation{
		{Workspace: true, Name: "studio_apps", Description: "List saved app projects in Studio.", Handle: func(owner string, _ json.RawMessage) (any, error) {
			var saved apps.CollectionResponse
			if err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &saved); err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, v := range saved.Items {
				out = append(out, map[string]any{"name": v.Name, "slug": v.Slug, "updated": v.Updated})
			}
			return out, nil
		}},
		{Workspace: true, Name: "studio_builds", Description: "Read Studio app build history and status.", Handle: func(owner string, _ json.RawMessage) (any, error) {
			var history apps.BuildsResponse
			if err := (apps.Server{}).Builds(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &history); err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, v := range history.Items {
				out = append(out, map[string]any{"id": v.ID, "state": v.State, "title": buildTitle(v.Prompt), "updated": v.Updated})
			}
			return out, nil
		}},
	}
}
