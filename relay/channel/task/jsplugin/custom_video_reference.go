package jsplugin

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// Google and Gemini Omni need image bytes, so resolve HTTP references only
// after selecting a channel that needs them, using the gateway's guarded fetch.
func prepareVideoReference(c *gin.Context, pluginKey string, decoded any) error {
	body, _ := decoded.(map[string]any)
	switch pluginKey {
	case "google", "vertex-ai":
	case "vod-baidu-task":
		if body["vendor"] != "omni" {
			return nil
		}
		body, _ = body["request"].(map[string]any)
	default:
		return nil
	}
	images, _ := body["images"].([]any)
	if len(images) == 0 {
		return nil
	}
	// Bound all downloads for one submission by the same timeout and byte limit.
	maxMB := 20
	if constant.MaxFileDownloadMB > 0 {
		maxMB = min(maxMB, constant.MaxFileDownloadMB)
	}
	remaining := int64(maxMB) << 20
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	for i, image := range images {
		ref, ok := image.(string)
		if !ok {
			continue // Uploaded file placeholders are resolved by the host.
		}
		ref = strings.TrimSpace(ref)
		if !strings.Contains(ref, "://") {
			continue
		}
		dataURL, err := downloadVideoImage(ctx, ref, &remaining)
		if err != nil {
			return err
		}
		images[i] = dataURL
	}
	return nil
}

func downloadVideoImage(ctx context.Context, ref string, remaining *int64) (string, error) {
	parsed, err := url.Parse(ref)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || service.ValidateSSRFProtectedFetchURL(ref) != nil {
		return "", errors.New("input_reference image URL is not allowed")
	}
	fetch, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", errors.New("input_reference image URL is invalid")
	}
	response, err := service.GetSSRFProtectedHTTPClient().Do(fetch)
	if err != nil {
		return "", errors.New("could not download input_reference image")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", errors.New("could not download input_reference image")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, *remaining+1))
	if err != nil || int64(len(data)) > *remaining {
		return "", errors.New("could not read input_reference image within the upload size limit")
	}
	mimeType := http.DetectContentType(data)
	if mimeType != "image/png" && mimeType != "image/jpeg" {
		return "", errors.New("input_reference image must be PNG or JPEG")
	}
	*remaining -= int64(len(data))
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}
