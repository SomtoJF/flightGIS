package tools

import (
	"embed"
	"strings"
	"text/template"
)

//go:embed prompts/chat_history.go.tmpl
var chatHistoryPromptFiles embed.FS

var (
	chatHistoryPrompts = template.Must(template.ParseFS(chatHistoryPromptFiles, "prompts/chat_history.go.tmpl"))
	searchDescription  = renderChatHistoryPrompt("searchDescription")
	rangeDescription   = renderChatHistoryPrompt("rangeDescription")
)

func renderChatHistoryPrompt(name string) string {
	var output strings.Builder
	if err := chatHistoryPrompts.ExecuteTemplate(&output, name, nil); err != nil {
		panic(err)
	}
	return strings.TrimSpace(output.String())
}
