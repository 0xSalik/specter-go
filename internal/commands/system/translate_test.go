package system

import (
	"encoding/json"
	"testing"
)

func TestFlexIntDecodesNumberOrString(t *testing.T) {
	for raw, want := range map[string]flexInt{
		`200`:   200,
		`"403"`: 403,
		`"ok"`:  0,
		`null`:  0,
	} {
		var f flexInt
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatalf("flexInt(%s): %v", raw, err)
		}
		if f != want {
			t.Errorf("flexInt(%s) = %d, want %d", raw, f, want)
		}
	}
}

func TestBestMatchExcluding(t *testing.T) {
	resp := translationResp{}
	resp.Matches = []struct {
		Translation string  `json:"translation"`
		Match       float64 `json:"match"`
	}{
		{Translation: "testvalue", Match: 1},
		{Translation: "hello", Match: 0.99}, // untranslated echo of the source
		{Translation: "hola", Match: 0.85},
		{Translation: "buenas", Match: 0.5},
	}
	if got := bestMatchExcluding(resp, "hello"); got != "hola" {
		t.Fatalf("bestMatchExcluding = %q, want hola", got)
	}
	if got := bestMatchExcluding(translationResp{}, "hello"); got != "" {
		t.Fatalf("empty response gave %q, want empty", got)
	}
}
