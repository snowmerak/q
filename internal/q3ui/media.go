package q3ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/snowmerak/q/v3/internal/workmedia"
)

// Receive files in the same authenticated send operation. No unclaimed
// uploads or client-specified local paths are needed.
func readMedia(w http.ResponseWriter, r *http.Request) (request, error) {
	var req request
	r.Body = http.MaxBytesReader(w, r.Body, workmedia.MaxUpload+(3<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return req, err
	}
	var size int
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return req, err
		}
		switch part.FormName() {
		case "request":
			if req.Action != "" {
				return req, errors.New("중복된 요청입니다")
			}
			data, err := io.ReadAll(io.LimitReader(part, (2<<20)+1))
			if err != nil || len(data) > 2<<20 || json.Unmarshal(data, &req) != nil || req.Action != "send" {
				return req, errors.New("첨부 요청을 확인하세요")
			}
		case "file":
			if req.Action != "send" || part.FileName() == "" || len(req.files) >= 32 {
				return req, errors.New("파일 이름과 첨부 개수를 확인하세요 (최대 32개)")
			}
			data, err := io.ReadAll(io.LimitReader(part, int64(workmedia.MaxUpload-size)+1))
			if err != nil {
				return req, err
			}
			size += len(data)
			if size > workmedia.MaxUpload {
				return req, errors.New("첨부파일 합계를 64 MiB 이하로 줄여 주세요")
			}
			req.files = append(req.files, workmedia.File{Name: part.FileName(), Data: data})
		default:
			return req, errors.New("알 수 없는 첨부 요청입니다")
		}
	}
	req.attachments, err = workmedia.PrepareFiles(req.files, req.ImageMaxEdge)
	return req, err
}
