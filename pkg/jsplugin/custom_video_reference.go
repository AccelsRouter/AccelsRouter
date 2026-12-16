package jsplugin

import (
	"errors"
	"maps"
	"strings"
)

// NormalizeVideoReference preserves the public JSON reference object for plugins
// that already understand it, and adapts the URL to the string used by the
// older built-in video decoders.
func NormalizeVideoReference(request ProtocolRequestContext, pluginKey string) (ProtocolRequestContext, error) {
	if request.Protocol != "openai_video" || request.Operation != "create" {
		return request, nil
	}
	switch pluginKey {
	case "alibaba", "doubao", "google", "hailuo", "jimeng", "kling", "miorouter", "mulerouter", "tokendance", "vertex-ai", "vidu", "vod-baidu-task":
	default:
		return request, nil
	}
	body, _ := request.Body.(map[string]any)
	value, _ := body["value"].(map[string]any)
	reference, ok := value["input_reference"]
	if !ok || reference == nil {
		return request, nil
	}
	if _, ok := reference.(string); ok {
		return request, nil
	}
	object, _ := reference.(map[string]any)
	imageURL, _ := object["image_url"].(string)
	if strings.TrimSpace(imageURL) == "" || len(object) != 1 {
		return request, errors.New("input_reference must be an image URL or an object containing only image_url")
	}
	return WithVideoReference(request, strings.TrimSpace(imageURL)), nil
}

// WithVideoReference replaces the decoder's view without mutating a shared
// request, which can be seen by more than one channel candidate.
func WithVideoReference(request ProtocolRequestContext, reference string) ProtocolRequestContext {
	body := maps.Clone(request.Body.(map[string]any))
	value := maps.Clone(body["value"].(map[string]any))
	value["input_reference"] = reference
	body["value"] = value
	request.Body, request.RequestBody, request.BodyText = body, value, nil
	return request
}
