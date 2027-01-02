package workmedia

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// Bound local memory during multipart decoding and JSON encoding, independently
// of the provider's context limit. Images have their own tighter pixel budget.
const MaxUpload = 64 << 20

type File struct {
	Name string
	Data []byte
}

type Attachment struct {
	ID, Name, MIME string
	Size           int
}

func mediaType(data []byte) string {
	if len(data) < 12 {
		return ""
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "audio/wave":
		return "audio/wav"
	case "audio/mpeg", "video/mp4", "video/webm":
		return mime
	case "application/ogg":
		return "audio/ogg"
	}
	switch {
	case Supported(mime):
		return mime
	case bytes.HasPrefix(data, []byte("fLaC")):
		return "audio/flac"
	case data[0] == 0xff && data[1]&0xe6 == 0xe2:
		return "audio/mpeg"
	case string(data[4:12]) == "ftypqt  ":
		return "video/quicktime"
	}
	return ""
}

// PrepareFiles sniffs the content, never trusting file extensions or the
// multipart MIME header. Only the display name survives from the upload.
func PrepareFiles(files []File, edge int) ([]Attachment, error) {
	if len(files) == 0 {
		return nil, errors.New("첨부할 파일을 선택하세요")
	}
	var images []Image
	var indices []int
	refs := make([]Attachment, len(files))
	total := 0
	for i, f := range files {
		total += len(f.Data)
		if total > MaxUpload {
			return nil, errors.New("첨부파일 합계를 64 MiB 이하로 줄여 주세요")
		}
		mime := mediaType(f.Data)
		if mime == "" {
			return nil, errors.New("지원하지 않거나 손상된 파일입니다. PNG, JPEG, GIF, WebP, MP4, WebM, MOV, WAV, MP3, FLAC, OGG를 사용하세요")
		}
		name := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		refs[i] = Attachment{ID: uuid.NewString(), Name: name, MIME: mime, Size: len(f.Data)}
		if Supported(mime) {
			images = append(images, Image{Data: f.Data})
			indices = append(indices, i)
		}
	}
	images, err := Prepare(images, edge)
	if err != nil {
		return nil, fmt.Errorf("이미지를 확인하세요 (최대 4장, 장당 4 MiB, 합계 8 MiB) · %w", err)
	}
	for j, img := range images {
		i := indices[j]
		total += len(img.Data) - refs[i].Size
		files[i].Data = img.Data
		refs[i].MIME, refs[i].Size = img.MIME(), len(img.Data)
	}
	if total > MaxUpload {
		return nil, errors.New("이미지 변환 후 첨부파일 합계가 64 MiB를 넘습니다. 크기를 줄여 주세요")
	}
	return refs, nil
}
