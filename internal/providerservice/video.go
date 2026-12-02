package providerservice
import ("context"; "errors"; "fmt"; "strings"; "github.com/xBukoPie/Agent-Hub/internal/modelgateway"; "github.com/xBukoPie/Agent-Hub/internal/providerconfig")
// validateVideoRequest requires explicit model capability and native adapter transport for every attached container.
func (s *Service) validateVideoRequest(ctx context.Context, provider providerconfig.Provider, adapter modelgateway.Provider, modelID string, messages []modelgateway.Message) error {
	required:=map[string]struct{}{}; total:=0
	for _,m:=range messages { for _,a:=range m.VideoAttachments {
		if err:=modelgateway.ValidateVideoAttachment(a); err!=nil { return fmt.Errorf("validate video attachment %q: %w",a.Name,err) }
		total+=len(a.Data); if total>modelgateway.MaxVideoInputBytes { return errors.New("combined video attachments exceed the 25 MiB inline request limit") }
		required[strings.ToLower(strings.TrimSpace(a.MIMEType))]=struct{}{}
	}}
	if len(required)==0 { return nil }
	transport,ok:=adapter.(modelgateway.VideoInputProvider); if !ok { return errors.New("the selected provider adapter does not support native video input transport") }
	for mimeType:=range required { if !transport.SupportsVideoInput(mimeType) { return fmt.Errorf("the selected provider adapter cannot transport video MIME type %q",mimeType) } }
	models,err:=s.providerModels(ctx,provider,false); if err!=nil { return fmt.Errorf("verify selected model video capability: %w",err) }
	for _,model:=range models { if model.Ref.ID==modelID { if !modelDeclaresVideoInput(model) { return errors.New("the selected model does not explicitly declare video input support") }; return nil } }
	return errors.New("the selected model is no longer present in the provider catalog")
}
func modelDeclaresVideoInput(model modelgateway.Model) bool {
	supported:=false
	for _,d:=range model.CapabilityDetails {
		if d.Operation!=modelgateway.OperationVideoUnderstanding || d.Direction!=modelgateway.CapabilityInput || d.Modality!=modelgateway.ModalityVideo { continue }
		if d.Verification==modelgateway.CapabilityUnsupported || d.Verification==modelgateway.CapabilityStale { return false }
		if d.Verification==modelgateway.CapabilityDeclared || d.Verification==modelgateway.CapabilityVerified { supported=true }
	}
	return supported
}