package chat

import (
	"slices"
	"testing"
)

func TestParseTurnSuggestions(t *testing.T) {
	for _, test := range []struct {
		name   string
		field  string
		wanted []string
	}{
		{name: "omitted"},
		{name: "null", field: `,"suggestions":null`},
		{name: "empty", field: `,"suggestions":[]`},
		{name: "blank", field: `,"suggestions":[" "]`},
		{name: "present", field: `,"suggestions":[" Check the map ","Check the map","Review the plan"]`, wanted: []string{"Check the map", "Review the plan"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, first := range []bool{true, false} {
				content := `{"reply":"Ready"`
				if first {
					content += `,"title":"Survey"`
				}
				turn, err := parseTurn(content+test.field+"}", first)
				if err != nil || turn.Reply != "Ready" || !slices.Equal(turn.Suggestions, test.wanted) ||
					(test.wanted == nil && turn.Suggestions != nil) {
					t.Fatalf("first=%t: got %+v, err=%v", first, turn, err)
				}
			}
		})
	}
}
