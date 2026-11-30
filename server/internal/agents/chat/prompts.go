package chat

import (
	"embed"
	"strings"
	"text/template"
)

//go:embed prompts/system.go.tmpl
var promptFiles embed.FS

var (
	prompts = template.Must(template.ParseFS(promptFiles, "prompts/system.go.tmpl"))

	startPrompt = renderSystemPrompt(true)
	replyPrompt = renderSystemPrompt(false)
)

func renderSystemPrompt(first bool) string {
	var output strings.Builder
	if err := prompts.ExecuteTemplate(&output, "system.go.tmpl", first); err != nil {
		panic(err)
	}
	return strings.TrimSpace(output.String())
}
