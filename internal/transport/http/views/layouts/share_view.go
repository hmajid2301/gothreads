package layouts

import "fmt"

// ShareView is the owner context for a public share page. Its zero value
// means "the signed-in user's own pages".
type ShareView struct {
	Token     string
	OwnerName string
}

// Shared reports whether this is a share page.
func (v ShareView) Shared() bool { return v.Token != "" }

// URL prefixes an app path with the share's /s/{token} root when shared, so
// templates never build share links by hand.
func (v ShareView) URL(path string) string {
	if !v.Shared() {
		return path
	}
	return fmt.Sprintf("/s/%s%s", v.Token, path)
}
