package modelrouter

import (
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestRankRequiresExplicitAudioInputCapability(t *testing.T) {
	audio := candidate("p", "audio", Evidence{})
	audio.Model.CapabilitiesKnown = false
	audio.Model.CapabilityDetails = []modelgateway.CapabilityDetail{{
		Operation: modelgateway.OperationAudioUnderstanding,
		Direction: modelgateway.CapabilityInput,
		Modality: modelgateway.ModalityAudio,
		Verification: modelgateway.CapabilityDeclared,
		Source: modelgateway.CapabilitySourceProviderAPI,
	}}
	textOnly := candidate("p", "text-only", Evidence{})

	got, err := Rank(PreferenceBalance, []Candidate{audio, textOnly}, Requirements{RequireAudioInput: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Candidate.Model.Ref.ID != "audio" {
		t.Fatalf("audio capability filtering = %#v, want only the declared audio model", got)
	}
}
