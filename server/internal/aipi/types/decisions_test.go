package types

import (
	"encoding/json"
	"testing"
)

func TestDecodeJevRelevanceAnswer(t *testing.T) {
	for _, tc := range []struct {
		json      string
		want      float64
		wantValue bool
	}{
		{`{"type":"noul","noul":true,"value":false}`, 1, false},
		{`{"type":"noul","noul":false}`, 0, false},
		{`{"type":"noul","noul":0.82}`, 0.82, false},
		{`{"type":"noul","value":true}`, 1, true},
		{`{"type":"noul","noul":null,"value":0.25}`, 0.25, true},
	} {
		t.Run(tc.json, func(t *testing.T) {
			var answer JevAnswer
			if err := json.Unmarshal([]byte(tc.json), &answer); err != nil {
				t.Fatal(err)
			}
			score := answer.Noul
			if tc.wantValue {
				score = answer.Value
			}
			if answer.Type != "noul" || score == nil || *score != tc.want {
				t.Fatalf("parsed an unexpected answer: %+v", answer)
			}
		})
	}
	var invalid JevAnswer
	if err := json.Unmarshal([]byte(`{"type":"noul","noul":{}}`), &invalid); err == nil {
		t.Fatal("invalid decision decoded successfully")
	}
}
