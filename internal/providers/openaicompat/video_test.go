package openaicompat
import ("strings";"testing";"github.com/xBukoPie/Agent-Hub/internal/modelgateway")
func TestRejectVideoAttachmentsForChatCompletionsTransport(t *testing.T) {
	err:=rejectVideoAttachments([]modelgateway.Message{{VideoAttachments:[]modelgateway.VideoAttachment{{Name:"clip.mp4",MIMEType:"video/mp4",Data:[]byte("raw")}}}})
	if err==nil || !strings.Contains(err.Error(),"does not support video attachments") { t.Fatalf("error=%v",err) }
}