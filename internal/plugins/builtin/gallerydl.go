package builtin

import (
	"context"
	"io"
	"strings"

	"keepit/internal/plugins"
)

const maxGalleryFiles = 50

// galleryDL lists the pictures of a post on a picture site.
func galleryDL(ctx context.Context, request plugins.Request, _ io.Writer) plugins.Result {
	entries, err := gallery(ctx, request, "--range", "1-50")
	if err != nil {
		message, permanent := plugins.Reason(err.Error())
		return failed(message, permanent)
	}
	var result plugins.Result
	for _, e := range entries {
		if result.Title == "" {
			result.Title = firstLine(text(e.info, "title", "description", "content", "caption"), 80)
		}
		if result.Text == "" {
			result.Text = text(e.info, "description", "content", "caption")
		}
		switch {
		case !strings.HasPrefix(e.url, "https://") && !strings.HasPrefix(e.url, "http://"):
		case videoFile.MatchString(e.url):
			result.HasVideo = true
		case len(result.Media) < maxGalleryFiles:
			result.Media = append(result.Media, plugins.Media{Type: "image", URL: e.url})
		}
	}
	if len(result.Media) == 0 && !result.HasVideo {
		message, permanent := plugins.Reason(reported(entries))
		if reported(entries) == "" {
			message, permanent = "No pictures were found.", true
		}
		return failed(message, permanent)
	}
	return result
}
