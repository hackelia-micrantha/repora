package journal

import (
	"encoding/json"
	"fmt"
	"strings"

	"repoctl/internal/promotion"
)

func (w Writer) WritePromotion(id string, phase Phase, p promotion.Plan, outcome promotion.Outcome) (string, error) {
	if !validIdentifier(id) || !validPhase(phase) {
		return "", fmt.Errorf("invalid promotion journal identity")
	}
	data, err := json.Marshal(struct {
		Kind        string            `json:"kind"`
		Version     int               `json:"version"`
		ExecutionID string            `json:"executionId"`
		Phase       Phase             `json:"phase"`
		Plan        promotion.Plan    `json:"plan"`
		Outcome     promotion.Outcome `json:"outcome,omitempty"`
	}{"repora.promotion-journal", 1, id, phase, p, outcome})
	if err != nil {
		return "", err
	}
	return w.writeEncoded("promotion--"+id+"--"+strings.ToLower(string(phase))+".json", data)
}
