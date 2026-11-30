package types

import (
	"encoding/json"
	"fmt"
)

// UnmarshalJSON normalizes boolean and numeric relevance decisions to scores.
func (a *JevAnswer) UnmarshalJSON(data []byte) error {
	type answerFields JevAnswer
	var decoded JevAnswer
	wire := struct {
		*answerFields
		Noul  json.RawMessage `json:"noul"`
		Value json.RawMessage `json:"value"`
	}{answerFields: (*answerFields)(&decoded)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}

	var err error
	decoded.Noul, err = decodeJevScore(wire.Noul)
	if err != nil {
		return fmt.Errorf("noul: %w", err)
	}
	if decoded.Noul == nil && (decoded.Type == "noul" || decoded.Type == "") {
		decoded.Value, err = decodeJevScore(wire.Value)
		if err != nil {
			return fmt.Errorf("value: %w", err)
		}
	}
	*a = decoded
	return nil
}

func decodeJevScore(raw json.RawMessage) (*float64, error) {
	switch string(raw) {
	case "", "null":
		return nil, nil
	case "true", `"true"`:
		score := 1.0
		return &score, nil
	case "false", `"false"`:
		score := 0.0
		return &score, nil
	}
	var score float64
	if err := json.Unmarshal(raw, &score); err != nil {
		return nil, fmt.Errorf("expected a boolean or numeric decision")
	}
	return &score, nil
}
