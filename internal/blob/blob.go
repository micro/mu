// Package blob is where user content lives: uploaded files, archived images —
// the things that accumulate and have to survive.
//
// It exists because "the disk" is the wrong answer for those on a hosted
// instance. A droplet's volume is small, is not replicated, and goes with the
// droplet; a user's files should not. Object storage is the right shape, and
// S3's protocol is the one every provider speaks — DigitalOcean Spaces,
// Cloudflare R2, Backblaze B2, MinIO, and S3 itself.
//
// What does *not* belong here is the instance's own working state: news.html,
// markets.html, mail.json, the caches each service rebuilds. Those are derived,
// rewritten constantly, and wanted fast and local. Putting them behind a network
// call would buy nothing and cost latency on every page.
//
// With nothing configured this is the local disk, exactly as before, so a
// self-hoster who wants one binary and a directory keeps having that.
package blob

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"mu/internal/data"
	"mu/internal/settings"
)

// Store is somewhere bytes live under a key.
type Store interface {
	Put(key string, content []byte, contentType string) error
	Get(key string) ([]byte, error)
	Delete(key string) error
	// Name describes the store for the status page and logs.
	Name() string
}

// ErrNotFound distinguishes an absent durable object from an unavailable or
// misconfigured store. Recovery code must never overwrite a key merely because
// a read failed for some other reason.
var ErrNotFound = errors.New("blob not found")

var (
	mu      sync.Mutex
	current Store
	// configured remembers the settings the current store was built from, so a
	// change at /admin/config takes effect without a restart.
	configured string
)

const (
	portableMaxKeys  = 100000
	portableMaxBytes = int64(512 << 20)
)

// Default returns the configured store: S3-compatible when a bucket and
// credentials are set, otherwise the local disk. An explicit endpoint is only
// needed for providers other than AWS.
func Default() Store {
	cfg := configFingerprint()

	mu.Lock()
	defer mu.Unlock()
	if current != nil && configured == cfg {
		return current
	}

	s3, err := newS3FromSettings()
	switch {
	case err != nil:
		// A half-configured bucket is a mistake worth seeing, but it must not
		// take the service down: falling back to disk keeps files working while
		// somebody fixes the settings.
		fmt.Printf("blob: object storage is configured but unusable (%v); using local disk\n", err)
		current = Local{}
	case s3 != nil:
		current = s3
	default:
		current = Local{}
	}
	configured = cfg
	return current
}

func configFingerprint() string {
	return strings.Join([]string{
		settings.Get("S3_ENDPOINT"),
		settings.Get("S3_BUCKET"),
		settings.Get("S3_REGION"),
		s3AccessKey(),
		s3SecretKey(),
	}, "|")
}

// Local stores bytes on this machine, under the data directory.
type Local struct{}

func (Local) Put(key string, content []byte, _ string) error {
	return data.SaveFile(key, string(content))
}

func (Local) Get(key string) ([]byte, error) {
	b, err := data.LoadFile(key)
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	return b, err
}

func (Local) Delete(key string) error { return data.DeleteFile(key) }

func (Local) Name() string { return "local disk" }

// Put stores bytes in the configured store.
func Put(key string, content []byte, contentType string) error {
	return Default().Put(key, content, contentType)
}

// Get reads bytes back, falling back to the local disk when the configured
// store does not have them.
//
// The fallback is what makes switching to object storage safe on an instance
// that already has files: everything written before the switch is still on
// disk, and would otherwise read as missing. New writes go to the new store, old
// reads keep working, and no migration has to happen before the change is made.
func Get(key string) ([]byte, error) {
	s := Default()
	b, err := s.Get(key)
	if err == nil {
		return b, nil
	}
	if _, isLocal := s.(Local); isLocal {
		return nil, err
	}
	if local, lerr := (Local{}).Get(key); lerr == nil {
		return local, nil
	} else if !errors.Is(lerr, ErrNotFound) {
		return nil, lerr
	}
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	return nil, err
}

// primaryStore resolves the configured durable store without Default's
// availability fallback. Recovery must fail closed when object storage is
// configured incorrectly: treating the local disk as primary could hide an
// existing remote object and make a restore appear complete when it is not.
func primaryStore() (Store, error) {
	s3, err := newS3FromSettings()
	if err != nil {
		return nil, err
	}
	if s3 != nil {
		return s3, nil
	}
	return Local{}, nil
}

// GetPrimary reads only the configured durable store. Unlike Get it does not
// fall back to a pre-migration local copy when object storage is unavailable or
// misconfigured. Recovery conflict checks need this distinction before
// deciding a key is free.
func GetPrimary(key string) ([]byte, error) {
	s, err := primaryStore()
	if err != nil {
		return nil, err
	}
	return s.Get(key)
}

// PutPrimary writes only to the configured durable store. Recovery uses this
// instead of Put so incomplete object-store settings cannot silently redirect
// restored bytes to local disk.
func PutPrimary(key string, content []byte, contentType string) error {
	s, err := primaryStore()
	if err != nil {
		return err
	}
	return s.Put(key, content, contentType)
}

// Delete removes bytes from the configured store, and from the local disk if a
// pre-switch copy is still there.
func Delete(key string) error {
	s := Default()
	err := s.Delete(key)
	if _, isLocal := s.(Local); !isLocal {
		_ = (Local{}).Delete(key)
	}
	return err
}

// DeletePrimary removes only the object written to the configured store. It is
// used to roll back a failed recovery write without deleting an older local
// fallback that existed before the attempt.
func DeletePrimary(key string) error {
	s, err := primaryStore()
	if err != nil {
		return err
	}
	return s.Delete(key)
}

// WalkPortable visits durable object-store bytes that must travel with an
// instance backup. Derived thumbnails, remote-image caches and map tiles are
// intentionally absent: they can be rebuilt and are not user records.
//
// A broken object-store configuration is an error here rather than the local
// fallback used by live requests. A portable backup must never report success
// while silently omitting the only copy of a person's files.
func WalkPortable(visit func(key string, content []byte) error) error {
	s3, err := newS3FromSettings()
	if err != nil {
		return err
	}
	if s3 == nil {
		return nil
	}
	prefixes := []string{"files/", "images/daily/", "images/gen/", "browser/shots/"}
	seen := map[string]bool{}
	var keys []string
	for _, prefix := range prefixes {
		listed, err := s3.list(prefix)
		if err != nil {
			return err
		}
		for _, key := range listed {
			if key == "" || strings.HasSuffix(key, "/") || strings.HasSuffix(key, ".thumb640.jpg") || seen[key] {
				continue
			}
			seen[key] = true
			keys = append(keys, key)
			if len(keys) > portableMaxKeys {
				return fmt.Errorf("object-store backup contains too many durable objects: %d", len(keys))
			}
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		content, err := s3.get(key, portableMaxBytes)
		if err != nil {
			return err
		}
		if err := visit(key, content); err != nil {
			return err
		}
	}
	return nil
}
