package modelrouter
import ("testing"; "github.com/xBukoPie/Agent-Hub/internal/modelgateway")
func TestAnalyzeRequestRequiresVideoInputAndExactMIMEs(t *testing.T) {
	a,err:=AnalyzeRequest([]modelgateway.Message{{Role:modelgateway.RoleUser,VideoAttachments:[]modelgateway.VideoAttachment{{Name:"a.mp4",MIMEType:"video/mp4",Data:[]byte("x")},{Name:"b.webm",MIMEType:"video/webm",Data:[]byte("x")}}}},nil,512)
	if err!=nil { t.Fatal(err) }; if !a.Requirements.RequireVideoInput { t.Fatal("video input requirement missing") }
	got:=a.Requirements.VideoInputMIMETypes; if len(got)!=2 || got[0]!="video/mp4" || got[1]!="video/webm" { t.Fatalf("MIME types=%v",got) }
}
func TestAnalyzeRequestRejectsInvalidVideoMIME(t *testing.T) {
	_,err:=AnalyzeRequest([]modelgateway.Message{{Role:modelgateway.RoleUser,VideoAttachments:[]modelgateway.VideoAttachment{{MIMEType:"image/png",Data:[]byte("x")}}}},nil,512)
	if err==nil { t.Fatal("expected invalid MIME rejection") }
}