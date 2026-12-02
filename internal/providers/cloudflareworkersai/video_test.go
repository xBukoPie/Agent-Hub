package cloudflareworkersai

import (
	"context"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestGenerateRejectsVideoBeforeNetworkRequest(t *testing.T) {
	p,err:=New(Config{ID:"cloudflare",Name:"Cloudflare",AccountID:"0123456789abcdef0123456789abcdef"})
	if err!=nil { t.Fatal(err) }
	_,err=p.Generate(context.Background(),modelgateway.GenerateRequest{
		Model:modelgateway.ModelRef{ProviderID:"cloudflare",ID:"model"},
		Messages:[]modelgateway.Message{{Role:modelgateway.RoleUser,VideoAttachments:[]modelgateway.VideoAttachment{{Name:"clip.mp4",MIMEType:"video/mp4",Data:[]byte("raw")}}}},
	})
	if err==nil || !strings.Contains(err.Error(),"does not currently support video attachments") { t.Fatalf("error=%v",err) }
}
