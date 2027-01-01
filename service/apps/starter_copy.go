package apps

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
)

type starterCopy struct {
	name, description, tags, icon string
	source, digest                string
}

// Only reviewed, versioned XYZ sources may supply code to the private copy form.
var starterCopies = map[string]starterCopy{
	"atlas": {
		name:        "Atlas",
		description: "Find places, plan journeys and check nearby transport and weather.",
		tags:        "maps,travel,transport",
		icon:        `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40"><rect width="40" height="40" rx="12" fill="#104c49"/><path fill="white" d="M8 30 20 6l12 24-12-6Z"/><circle fill="#ff9965" cx="20" cy="30" r="3"/></svg>`,
		source:      "https://raw.githubusercontent.com/micro/xyz/5dd69f979b0d543c89f9365de1fe6a94194b7bef/atlas/apps/map/index.html",
		digest:      "a1939bd078ff6059dc06a87ed9f0b9c3591b0087217593cc7fcb355ea72878f0",
	},
}

func loadStarterCopy(ctx context.Context, key string, fetch catalogFetch) (starterCopy, string, error) {
	example, ok := starterCopies[key]
	if !ok {
		return starterCopy{}, "", errors.New("unknown starter")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	body, err := fetch(ctx, example.source, MaxHTMLSize)
	if err != nil {
		return starterCopy{}, "", err
	}
	if len(body) == 0 || len(body) > MaxHTMLSize || fmt.Sprintf("%x", sha256.Sum256(body)) != example.digest {
		return starterCopy{}, "", errors.New("starter content mismatch")
	}
	return example, string(body), nil
}
