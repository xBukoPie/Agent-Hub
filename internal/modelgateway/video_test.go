package modelgateway
import "testing"
func TestValidateVideoAttachmentContainerSignatures(t *testing.T) {
	tests:=[]struct{name,mime string;data []byte;bad bool}{
		{"mp4","video/mp4",[]byte{0,0,0,24,'f','t','y','p','i','s','o','m'},false},
		{"mov","video/quicktime",[]byte{0,0,0,24,'f','t','y','p','q','t',' ',' '},false},
		{"webm","video/webm",[]byte{0x1a,0x45,0xdf,0xa3},false},
		{"avi","video/x-msvideo",[]byte{'R','I','F','F',0,0,0,0,'A','V','I',' '},false},
		{"fake","video/mp4",[]byte("not video"),true},
		{"unsupported","video/x-matroska",[]byte("x"),true},
	}
	for _,tt:=range tests { t.Run(tt.name,func(t *testing.T){ err:=ValidateVideoAttachment(VideoAttachment{Name:tt.name,MIMEType:tt.mime,Data:tt.data}); if (err!=nil)!=tt.bad { t.Fatalf("error=%v wantErr=%v",err,tt.bad) } }) }
}
func TestValidateVideoAttachmentDoesNotModifyBytes(t *testing.T) {
	raw:=[]byte{0,0,0,24,'f','t','y','p','i','s','o','m'}
	a:=VideoAttachment{Name:"x.mp4",MIMEType:"video/mp4",Data:append([]byte(nil),raw...)}
	if err:=ValidateVideoAttachment(a); err!=nil { t.Fatal(err) }
	if string(a.Data)!=string(raw) { t.Fatal("validation modified original bytes") }
}