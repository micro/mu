package home

import (
	"crypto/sha256"
	"fmt"
	"os"

	"mu/internal/app"
	"mu/internal/data"
)

// Keep account deletion working for personal status files written before the
// Home status strip was retired.
func forgetPersonalStatus(owner string) {
	if err := data.DeleteFile(fmt.Sprintf("home-status/%x.json", sha256.Sum256([]byte("personal:"+owner)))); err != nil && !os.IsNotExist(err) {
		app.Log("home", "could not delete personal Home note: %v", err)
	}
}
