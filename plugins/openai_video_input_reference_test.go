package plugins_test

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIVideoReferenceReachesVendor(t *testing.T) {
	const first = "https://cdn.example/first.png"
	const last = "https://cdn.example/last.png"
	const dataURL = "data:image/png;base64,iVBORw0KGgo="
	upload := map[string]any{"kind": "multipart",
		"fields": map[string][]string{"prompt": {"a wave"}},
		"files":  []any{map[string]any{"field": "input_reference", "ref": "request_file:input_reference", "mimeType": "image/png"}},
	}
	for _, tc := range []struct {
		plugin, model string
		input         map[string]any
		multipart     bool
		path, want    string
		wantError     string
	}{
		{plugin: "google", model: "veo-3.1-generate-preview", input: map[string]any{"input_reference": map[string]any{"image_url": dataURL}}, path: "instances.0.image.inlineData.data", want: "iVBORw0KGgo="},
		{plugin: "vertex-ai", model: "veo-3.1-generate-preview", input: map[string]any{"input_reference": map[string]any{"image_url": dataURL}}, path: "instances.0.image.bytesBase64Encoded", want: "iVBORw0KGgo="},
		{plugin: "vertex-ai", model: "gemini-omni-flash-preview", input: map[string]any{"input_reference": dataURL}, path: "input.0.data", want: "iVBORw0KGgo="},
		{plugin: "alibaba", model: "wan3.0-video", input: map[string]any{"reference_images": []any{first}}, path: "input.media.0.type", want: "reference_image"},
		{plugin: "miorouter", model: "Berry1.0", input: map[string]any{"reference_images": []any{first}}, path: "input.payload.media.0.type", want: "reference_image"},
		{plugin: "alibaba", model: "wan3.0-video", multipart: true, path: "input.media.0.url.__fileRef", want: "request_file:input_reference"},
		{plugin: "alibaba", model: "wan2.7-t2v", input: map[string]any{"input_reference": first}, wantError: "text-to-video only"},
		{plugin: "tencent-wand", model: "wand-vega-video-1.0-lite", input: map[string]any{"input_reference": first}, path: "input.0.content.1.image_url", want: first},
		{plugin: "tencent-wand", model: "wand-vega-video-1.0-lite", multipart: true, wantError: "public image URL"},
		{plugin: "doubao", model: "dreamina-seedance-2-5-260628", input: map[string]any{"reference_images": []any{first}}, path: "content.0.role", want: "reference_image"},
		{plugin: "tokendance", model: "seedance-2.5", input: map[string]any{"first_frame": first, "last_frame": last}, path: "content.1.image_url.url", want: last},
		{plugin: "tokendance", model: "seedance-2.5", input: map[string]any{"reference_videos": []any{"https://cdn.example/ref.mp4"}, "reference_audios": []any{"https://cdn.example/ref.mp3"}}, path: "content.1.role", want: "reference_audio"},
		{plugin: "doubao", model: "dreamina-seedance-2-5-260628", input: map[string]any{"first_frame": first, "reference_images": []any{last}}, wantError: "cannot mix"},
		{plugin: "vertex-ai", model: "gemini-omni-flash-preview", input: map[string]any{"input_reference": dataURL, "images": []any{"data:image/jpeg;base64,/9j/"}}, path: "input.1.data", want: "/9j/"},
		{plugin: "doubao", model: "dreamina-seedance-2-5-260628", input: map[string]any{"input_reference": first, "metadata": map[string]any{"last_frame": last}}, path: "content.1.role", want: "last_frame"},
		{plugin: "tokendance", model: "seedance-2.5", input: map[string]any{"input_reference": first, "images": []any{last}}, path: "content.1.role", want: "last_frame"},
		{plugin: "tokendance", model: "seedance-2.5", input: map[string]any{"input_reference": first}, path: "content.0.role", want: "first_frame"},
		{plugin: "tokendance", model: "seedance-2.5", input: map[string]any{"metadata": map[string]any{"content": []any{map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": first}}}}}, path: "content.0.role", want: "reference_image"},
		{plugin: "tokendance", model: "seedance-2.5", input: map[string]any{"input_reference": first, "metadata": map[string]any{"content": []any{map[string]any{"type": "video_url", "role": "reference_video"}}}}, wantError: "cannot mix"},
		{plugin: "vod-baidu-task", model: "happyhorse-1.0-i2v", multipart: true, path: "input.media.0.url.__fileRef", want: "request_file:input_reference"},
		{plugin: "vod-baidu-task", model: "pixversev5.6", multipart: true, wantError: "reference images must be URLs"},
		{plugin: "vidu", model: "viduq3", input: map[string]any{"input_reference": map[string]any{"image_url": first}}, path: "images.0", want: first},
	} {
		t.Run(tc.plugin+"/"+tc.model+"/"+tc.path+tc.wantError, func(t *testing.T) {
			source, err := builtinplugins.Source(tc.plugin)
			require.NoError(t, err)
			plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: tc.plugin})
			require.NoError(t, err)
			body := upload
			if !tc.multipart {
				tc.input["prompt"] = "a wave"
				body = map[string]any{"kind": "json", "value": tc.input}
			}
			request, err := jsplugin.NormalizeVideoReference(jsplugin.ProtocolRequestContext{
				RouteRequestContext: jsplugin.RouteRequestContext{Body: body},
				Protocol:            "openai_video", Operation: "create", Model: tc.model,
			}, tc.plugin)
			require.NoError(t, err)
			decoded, err := plugin.CallProtocolDecode(t.Context(), 0, "openai_video", request)
			if err == nil {
				var result any
				result, err = plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"model": tc.model, "upstreamModel": tc.model, "action": decoded.Result["action"],
					"requestBody": decoded.Result["requestBody"], "baseUrl": "https://vendor.example",
					"apiKey": "sk-test", "auth": map[string]any{"projectId": "test-project"},
				})
				if tc.wantError == "" {
					require.NoError(t, err)
					raw, err := common.Marshal(result)
					require.NoError(t, err)
					value := gjson.GetBytes(raw, "body."+tc.path)
					assert.Equal(t, tc.want, value.String(), string(raw))
					assert.False(t, gjson.GetBytes(raw, "body.first_frame").Exists())
				}
			}
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
