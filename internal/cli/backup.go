package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mu/internal/backup"
	"mu/internal/dir"
	"mu/internal/settings"
)

const backupHelp = `mu backup — create, verify and test a portable instance backup

USAGE
  mu backup create ARCHIVE.tar.gz
  mu backup verify ARCHIVE.tar.gz
  mu backup restore ARCHIVE.tar.gz --to NEW_DIRECTORY

Create includes data, durable object-store output, the search index, encryption
keys and ~/.mu/.env, with a SHA-256 manifest. The archive is sensitive. Restore
verifies every file and only writes to a directory that does not exist; it will
not replace the live ~/.mu tree. Process environment supplied outside ~/.mu is
not included.`

func runBackup(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(backupHelp)
		return 0
	}
	action := args[0]
	args = args[1:]
	switch action {
	case "create":
		if len(args) != 1 {
			return backupUsage("create needs one archive path")
		}
		return createBackup(args[0])
	case "verify":
		if len(args) != 1 {
			return backupUsage("verify needs one archive path")
		}
		return verifyBackup(args[0])
	case "restore":
		archive, destination, err := restoreArgs(args)
		if err != nil {
			return backupUsage(err.Error())
		}
		return restoreBackup(archive, destination)
	default:
		return backupUsage("unknown backup command: " + action)
	}
}

func backupUsage(message string) int {
	fmt.Fprintln(os.Stderr, message)
	fmt.Fprintln(os.Stderr, backupHelp)
	return 2
}

func createBackup(path string) int {
	// The server normally loads saved settings. Backup is an offline command,
	// so it must do the same before deciding whether object-store bytes need to
	// be copied into the portable archive.
	if err := settings.LoadForBackup(); err != nil {
		fmt.Fprintln(os.Stderr, "create backup: read saved settings:", err)
		return 1
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "create backup:", err)
		return 1
	}
	live, err := filepath.Abs(dir.Root())
	if err != nil {
		fmt.Fprintln(os.Stderr, "create backup:", err)
		return 1
	}
	if pathWithin(live, abs) {
		fmt.Fprintln(os.Stderr, "create backup: archive must be outside the live Micro directory")
		return 1
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "create backup:", err)
		return 1
	}
	manifest, createErr := backup.CreateArchive(f)
	if createErr == nil {
		createErr = f.Sync()
	}
	if closeErr := f.Close(); createErr == nil {
		createErr = closeErr
	}
	if createErr != nil {
		_ = os.Remove(abs)
		fmt.Fprintln(os.Stderr, "create backup:", createErr)
		return 1
	}
	fmt.Printf("Created %s with %d verified files.\n", abs, len(manifest.Files))
	return 0
}

func verifyBackup(path string) int {
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify backup:", err)
		return 1
	}
	defer f.Close()
	manifest, err := backup.VerifyArchive(f)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify backup:", err)
		return 1
	}
	fmt.Printf("Verified %s: %d files, created %s.\n", path, len(manifest.Files), manifest.Created.Format("2006-01-02 15:04:05 UTC"))
	for _, note := range manifest.External {
		fmt.Printf("Not included: %s.\n", note)
	}
	return 0
}

func restoreArgs(args []string) (archive, destination string, err error) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--to" && i+1 < len(args):
			i++
			destination = args[i]
		case strings.HasPrefix(args[i], "--to="):
			destination = strings.TrimPrefix(args[i], "--to=")
		case strings.HasPrefix(args[i], "-"):
			return "", "", fmt.Errorf("unknown flag: %s", args[i])
		case archive == "":
			archive = args[i]
		default:
			return "", "", fmt.Errorf("unexpected argument: %s", args[i])
		}
	}
	if archive == "" || destination == "" {
		return "", "", fmt.Errorf("restore needs an archive and --to NEW_DIRECTORY")
	}
	return archive, destination, nil
}

func restoreBackup(path, destination string) int {
	abs, err := filepath.Abs(destination)
	if err != nil {
		fmt.Fprintln(os.Stderr, "restore backup:", err)
		return 1
	}
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "restore backup:", err)
		return 1
	}
	defer f.Close()
	manifest, err := backup.RestoreArchive(f, abs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "restore backup:", err)
		return 1
	}
	fmt.Printf("Restored and verified %d files to %s. Point a separate test instance at this directory before relying on the backup.\n", len(manifest.Files), abs)
	return 0
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
