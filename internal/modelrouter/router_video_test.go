package modelrouter
import ("testing"; "github.com/xBukoPie/Agent-Hub/internal/modelgateway")
func TestRankRequiresExplicitVideoUnderstandingCapability(t *testing.T) {
	m:=modelgateway.Model{Ref:modelgateway.ModelRef{ProviderID:"p",ID:"video"},Capabilities:modelgateway.ModelCapabilities{TextInput:true,TextOutput:true},CapabilitiesKnown:true,Availability:modelgateway.AvailabilityAvailable,Pricing:modelgateway.ModelPricing{Status:modelgateway.PricingFree},CapabilityDetails:[]modelgateway.CapabilityDetail{{Operation:modelgateway.OperationVideoUnderstanding,Direction:modelgateway.CapabilityInput,Modality:modelgateway.ModalityVideo,Verification:modelgateway.CapabilityDeclared,Source:modelgateway.CapabilitySourceProviderAPI}}}
	text:=m; text.Ref.ID="text"; text.CapabilityDetails=nil
	got,err:=Rank(PreferenceBalance,[]Candidate{{Model:m,ProviderEnabled:true},{Model:text,ProviderEnabled:true}},Requirements{RequireVideoInput:true})
	if err!=nil { t.Fatal(err) }; if len(got)!=1 || got[0].Candidate.Model.Ref.ID!="video" { t.Fatalf("ranked=%v",got) }
}