package blog

import (
	"fmt"
	"mu/internal/flag"
)

type commentModeration struct{}

func (commentModeration) Public(id string) bool {
	_, ok := ModerationPublication("comment", id)
	return ok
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
