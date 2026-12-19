package apps

import "mu/internal/flag"

type appModeration struct{}

func (appModeration) Public(id string) bool { _, ok := ModerationPublication(id); return ok }
func (appModeration) Get(id string) interface{} {
	c, ok := ModerationPublication(id)
	if !ok {
		return nil
	}
	return flag.PostContent{ID: id, Title: c.Title, Content: c.Text, AuthorID: c.Owner}
}
func (appModeration) RefreshCache()          {}
func (appModeration) Delete(id string) error { return DeleteApp(id) }
