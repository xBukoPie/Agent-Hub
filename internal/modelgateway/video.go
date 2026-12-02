package modelgateway
import ("bytes"; "errors"; "strings")
const MaxVideoInputBytes = 25 * 1024 * 1024
// VideoFormatForMIME recognizes containers, not provider transport support.
func VideoFormatForMIME(mimeType string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0])) {
	case "video/mp4": return "mp4", true
	case "video/quicktime": return "mov", true
	case "video/webm": return "webm", true
	case "video/x-msvideo", "video/avi": return "avi", true
	default: return "", false
	}
}
// ValidateVideoAttachment checks a leading container signature without decoding or modifying bytes.
func ValidateVideoAttachment(a VideoAttachment) error {
	if len(a.Data)==0 { return errors.New("video attachment is empty") }
	if len(a.Data)>MaxVideoInputBytes { return errors.New("video attachment exceeds the 25 MiB inline request limit") }
	format,ok:=VideoFormatForMIME(a.MIMEType); if !ok { return errors.New("video MIME type is not supported by the inline video contract") }
	switch format {
	case "mp4":
		if len(a.Data)<12 || !bytes.Equal(a.Data[4:8],[]byte("ftyp")) { return errors.New("video data does not contain an MP4 file-type box") }
	case "mov":
		if len(a.Data)<12 || !bytes.Equal(a.Data[4:8],[]byte("ftyp")) || !bytes.Equal(a.Data[8:12],[]byte("qt  ")) { return errors.New("video data does not contain a QuickTime file-type box") }
	case "webm":
		if len(a.Data)<4 || !bytes.Equal(a.Data[:4],[]byte{0x1a,0x45,0xdf,0xa3}) { return errors.New("video data does not contain a WebM/EBML header") }
	case "avi":
		if len(a.Data)<12 || !bytes.Equal(a.Data[:4],[]byte("RIFF")) || !bytes.Equal(a.Data[8:12],[]byte("AVI ")) { return errors.New("video data does not contain an AVI RIFF header") }
	}
	return nil
}