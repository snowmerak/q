package workmedia

import (
	"fmt"
	"net/http"
)

const (
	MaxImages     = 4
	MaxImageBytes = 4 << 20
	MaxTotalBytes = 8 << 20
)

type Image struct {
	Data []byte `json:"data"`
}

func (i Image) MIME() string { return http.DetectContentType(i.Data) }

func Supported(mime string) bool {
	return mime == "image/png" || mime == "image/jpeg" || mime == "image/webp" || mime == "image/gif"
}

func Validate(images []Image) error {
	if len(images) > MaxImages {
		return fmt.Errorf("attach up to %d images", MaxImages)
	}
	total := 0
	for _, image := range images {
		total += len(image.Data)
		if len(image.Data) > MaxImageBytes || total > MaxTotalBytes {
			return fmt.Errorf("images must be at most 4 MiB each and 8 MiB combined")
		}
		if !Supported(image.MIME()) {
			return fmt.Errorf("attach a PNG, JPEG, WebP, or GIF image")
		}
	}
	return nil
}
