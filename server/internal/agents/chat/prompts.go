package chat

import (
	"embed"
	"strings"
	"text/template"
)

//go:embed prompts/*.go.tmpl
var promptFiles embed.FS

var (
	prompts = template.Must(template.ParseFS(promptFiles, "prompts/*.go.tmpl"))

	startPrompt            = renderPrompt("system.go.tmpl", true)
	replyPrompt            = renderPrompt("system.go.tmpl", false)
	searchDescription      = renderPrompt("searchDescription", nil)
	rangeDescription       = renderPrompt("rangeDescription", nil)
	relevanceInstructions  = renderPrompt("relevanceInstructions", nil)
	relevanceKeepCriterion = renderPrompt("relevanceKeepCriterion", nil)
	relevanceDropCriterion = renderPrompt("relevanceDropCriterion", nil)
)

func renderPrompt(name string, data any) string {
	var output strings.Builder
	if err := prompts.ExecuteTemplate(&output, name, data); err != nil {
		panic(err)
	}
	return strings.TrimSpace(output.String())
}
