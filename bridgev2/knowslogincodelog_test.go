package bridgev2

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// The PIN, pairing code or QR payload of a login step signs in to the account:
// the client gets it, the logs do not.
func TestLoginStepLogLeavesOutTheDisplayedCode(t *testing.T) {
	step := &LoginStep{
		Type:   LoginStepTypeDisplayAndWait,
		StepID: "wait",
		DisplayAndWaitParams: &LoginDisplayAndWaitParams{
			Type: LoginDisplayTypeCode, Data: "802916", ImageURL: "mxc://example.com/802916",
		},
	}
	var out bytes.Buffer
	log := zerolog.New(&out)
	log.Debug().Object("next_step", step).Msg("Returning next login step")
	log.Debug().Any("display_and_wait", step.DisplayAndWaitParams).Msg("any")
	if strings.Contains(out.String(), "802916") {
		t.Fatalf("the code is in the logs: %s", out.String())
	}
	if !strings.Contains(out.String(), `"has_data":true`) {
		t.Fatalf("the logs do not say a code was shown: %s", out.String())
	}
	body, err := json.Marshal(step)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"data":"802916"`) {
		t.Fatalf("the client no longer gets the code: %s", body)
	}
}
