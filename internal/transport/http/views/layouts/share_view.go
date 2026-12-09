package layouts

import "fmt"

type ShareView struct {
	Token     string
	OwnerName string
}

func (v ShareView) Shared() bool { return v.Token != "" }

func (v ShareView) URL(path string) string {
	if !v.Shared() {
		return path
	}
	return fmt.Sprintf("/s/%s%s", v.Token, path)
}
