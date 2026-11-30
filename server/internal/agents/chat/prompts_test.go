package chat

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestSystemPromptTemplatesRenderXML(t *testing.T) {
	for _, prompt := range []string{startPrompt, replyPrompt} {
		var doc struct{ XMLName xml.Name }
		if err := xml.Unmarshal([]byte(prompt), &doc); err != nil {
			t.Fatalf("invalid XML prompt %q: %v", prompt, err)
		}
	}
	if !strings.Contains(startPrompt, "<title>") || strings.Contains(replyPrompt, "<title>") ||
		strings.Contains(startPrompt, "<tool_rules>") || !strings.Contains(replyPrompt, "<tool_rules>") {
		t.Fatal("start and reply prompts have incorrect instructions")
	}
}
