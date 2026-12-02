package providerservice

import (
	"context"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

type videoTestProvider struct{}
func (videoTestProvider) Descriptor() modelgateway.ProviderDescriptor { return modelgateway.ProviderDescriptor{ID:"test",Name:"test"} }
func (videoTestProvider) ListModels(context.Context) ([]modelgateway.Model,error) { return nil,nil }
func (videoTestProvider) Generate(context.Context,modelgateway.GenerateRequest) (modelgateway.GenerateResponse,error) { return modelgateway.GenerateResponse{},nil }

func TestValidateVideoRequestRejectsAdapterWithoutNativeTransport(t *testing.T) {
	s:=&Service{}
	msgs:=[]modelgateway.Message{{VideoAttachments:[]modelgateway.VideoAttachment{{Name:"clip.mp4",MIMEType:"video/mp4",Data:[]byte{0,0,0,24,'f','t','y','p','i','s','o','m'}}}}}
	err:=s.validateVideoRequest(context.Background(),providerconfig.Provider{},videoTestProvider{},"model",msgs)
	if err==nil || !strings.Contains(err.Error(),"does not support native video input transport") { t.Fatalf("error=%v",err) }
}

func TestModelDeclaresVideoInputRequiresDirectionalVideoCapability(t *testing.T) {
	model:=modelgateway.Model{CapabilityDetails:[]modelgateway.CapabilityDetail{{Operation:modelgateway.OperationVideoUnderstanding,Direction:modelgateway.CapabilityInput,Modality:modelgateway.ModalityVideo,Verification:modelgateway.CapabilityDeclared,Source:modelgateway.CapabilitySourceProviderAPI}}}
	if !modelDeclaresVideoInput(model) { t.Fatal("expected explicit video input declaration to be accepted") }
	model.CapabilityDetails[0].Verification=modelgateway.CapabilityUnsupported
	if modelDeclaresVideoInput(model) { t.Fatal("explicitly unsupported video input must be rejected") }
}
