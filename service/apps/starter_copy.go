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
		source:      "https://raw.githubusercontent.com/micro/xyz/8ca594052e689e86b503753da8473ef17d6a9025/atlas/apps/map/index.html",
		digest:      "90bab2e6211b8519fb907a8b2270c5f08d36994f04f0dc28690edf386d3f3499",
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
