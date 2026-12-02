package modelrouter

import (
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestAnalyzeRequestRequiresAudioInputForAudioAttachments(t *testing.T) {
	withAudio, err := AnalyzeRequest([]modelgateway.Message{{
		Role: modelgateway.RoleUser,
		Content: "Transcribe this recording.",
		AudioAttachments: []modelgateway.AudioAttachment{{
			Name: "sample.wav", MIMEType: "audio/wav", Data: []byte("RIFF\x00\x00\x00\x00WAVE"),
		}},
	}}, nil, 512)
	if err != nil {
		t.Fatal(err)
	}
	if !withAudio.Requirements.RequireAudioInput {
		t.Fatal("audio-bearing request did not require audio input")
	}

	textOnly, err := AnalyzeRequest([]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}}, nil, 512)
	if err != nil {
		t.Fatal(err)
	}
	if textOnly.Requirements.RequireAudioInput {
		t.Fatal("text-only request unexpectedly required audio input")
	}
	if withAudio.EstimatedInputTokens <= textOnly.EstimatedInputTokens {
		t.Fatal("audio attachment was not included in the context estimate")
	}
}
