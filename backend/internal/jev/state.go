package jev

import (
	"encoding/json"
	"fmt"
)

// marshalState serializes the state to a compact JSON string, which is the
// System One "state" payload type.
func marshalState(s FloodState) string {
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Sprintf(`{"error":"state encode failed"}`)
	}
	return string(b)
}
