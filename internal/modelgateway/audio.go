package modelgateway

import (
	"bytes"
	"errors"
	"mime"
	"strings"
)

const MaxAudioInputBytes = 25 * 1024 * 1024

// AudioFormatForMIME maps only formats supported by the OpenAI-compatible
// input_audio wire shape. Other audio MIME types may be stored locally but are
// not eligible for this transport.
func AudioFormatForMIME(mimeType string) (string, bool) {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(mimeType))
	if err != nil {
		return "", false
	}
	switch strings.ToLower(mediaType) {
	case "audio/wav", "audio/wave", "audio/x-wav":
		return "wav", true
	case "audio/mpeg":
		return "mp3", true
	default:
		return "", false
	}
}

// ValidateAudioAttachment checks the container signature for formats whose
// transport is supported. It does not decode, transcode, or modify the bytes.
func ValidateAudioAttachment(attachment AudioAttachment) error {
	if len(attachment.Data) == 0 {
		return errors.New("audio attachment is empty")
	}
	if len(attachment.Data) > MaxAudioInputBytes {
		return errors.New("audio attachment exceeds the 25 MiB provider request limit")
	}
	format, supported := AudioFormatForMIME(attachment.MIMEType)
	if !supported {
		return errors.New("audio MIME type is not supported by this transport")
	}
	switch format {
	case "wav":
		if len(attachment.Data) < 12 ||
			!bytes.Equal(attachment.Data[:4], []byte("RIFF")) ||
			!bytes.Equal(attachment.Data[8:12], []byte("WAVE")) {
			return errors.New("audio data does not contain a valid WAV container header")
		}
	case "mp3":
		isID3 := len(attachment.Data) >= 10 && bytes.Equal(attachment.Data[:3], []byte("ID3"))
		isMPEGFrame := len(attachment.Data) >= 2 &&
			attachment.Data[0] == 0xff && attachment.Data[1]&0xe0 == 0xe0
		if !isID3 && !isMPEGFrame {
			return errors.New("audio data does not contain an MP3 ID3 tag or MPEG frame header")
		}
	}
	return nil
}
