package blog

import (
	"fmt"
	"mu/internal/flag"
)

type commentModeration struct{}

var _ flag.PublicReporter = commentModeration{}

func (commentModeration) Public(id string) bool {
	_, ok := ModerationPublication("comment", id)
	return ok
}
func (commentModeration) ReportPublic(id, username string) (int, bool, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	c, ok := moderationPublicationLocked("comment", id)
	if !ok {
		return 0, false, fmt.Errorf("public comment not found")
	}
	return flag.AddRevision("comment", id, c.Revision, username)
}
func (commentModeration) Get(id string) interface{} {
	c, ok := ModerationPublication("comment", id)
	if !ok {
		return nil
	}
	return flag.PostContent{ID: id, Title: "Comment", Content: c.Text, AuthorID: c.Owner}
}
func (commentModeration) RefreshCache() {}
func (commentModeration) Delete(id string) error {
	return fmt.Errorf("use reversible hiding for comments")
}
