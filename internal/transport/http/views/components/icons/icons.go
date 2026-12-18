package icons

import (
	"embed"
	"strings"
)

//go:embed *.svg
var files embed.FS

var bodies = load()

func load() map[string]string {
	entries, err := files.ReadDir(".")
	if err != nil {
		panic(err)
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		raw, err := files.ReadFile(entry.Name())
		if err != nil {
			panic(err)
		}
		svg := strings.TrimSpace(string(raw))
		svg = svg[strings.Index(svg, ">")+1 : strings.LastIndex(svg, "</svg>")]
		out[strings.TrimSuffix(entry.Name(), ".svg")] = svg
	}
	return out
}

func Body(name string) (string, bool) {
	body, ok := bodies[name]
	return body, ok
}
