package modelgateway

import "testing"

func TestCapabilityDetailValidate(t *testing.T) {
	valid := CapabilityDetail{
		Operation: OperationSpeechGeneration,
		Direction: CapabilityOutput,
		Modality: ModalityAudio,
		Verification: CapabilityDeclared,
		Source: CapabilitySourceProviderDocs,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid capability rejected: %v", err)
	}
}

func TestCapabilityDetailRejectsInvalidMetadata(t *testing.T) {
	tests := []struct {
		name string
		detail CapabilityDetail
	}{
		{
			name: "missing operation",
			detail: CapabilityDetail{Direction: CapabilityInput, Modality: ModalityImage, Verification: CapabilityDeclared, Source: CapabilitySourceAdapter},
		},
		{
			name: "invalid direction",
			detail: CapabilityDetail{Operation: OperationImageUnderstanding, Direction: "both", Modality: ModalityImage, Verification: CapabilityDeclared, Source: CapabilitySourceAdapter},
		},
		{
			name: "unknown modality",
			detail: CapabilityDetail{Operation: OperationImageUnderstanding, Direction: CapabilityInput, Modality: "image-or-video", Verification: CapabilityDeclared, Source: CapabilitySourceAdapter},
		},
		{
			name: "invalid verification",
			detail: CapabilityDetail{Operation: OperationImageUnderstanding, Direction: CapabilityInput, Modality: ModalityImage, Verification: "probably", Source: CapabilitySourceAdapter},
		},
		{
			name: "invalid source",
			detail: CapabilityDetail{Operation: OperationImageUnderstanding, Direction: CapabilityInput, Modality: ModalityImage, Verification: CapabilityDeclared, Source: "guess"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.detail.Validate(); err == nil {
				t.Fatal("expected invalid capability metadata to be rejected")
			}
		})
	}
}
