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

// Google long-running operations serialize proto3 defaults by omission: a
// still-running operation has no `done` key at all. Treating that as
// unrecognized would count every normal poll as a failure and fail the task
// at the poll-failure threshold while the video is still rendering.
func TestVeoParseTaskResultTreatsMissingDoneAsInProgress(t *testing.T) {
	cases := []struct {
		name       string
		body       map[string]any
		wantStatus string
	}{
		{
			name:       "running operation omits done",
			body:       map[string]any{"name": "operations/abc", "metadata": map[string]any{"@type": "x"}},
			wantStatus: "IN_PROGRESS",
		},
		{
			name:       "explicit done false",
			body:       map[string]any{"name": "operations/abc", "done": false},
			wantStatus: "IN_PROGRESS",
		},
		{
			name:       "body without operation name is unrecognized",
			body:       map[string]any{"foo": "bar"},
			wantStatus: "UNKNOWN",
		},
		{
			name:       "operation error is failure",
			body:       map[string]any{"name": "operations/abc", "done": true, "error": map[string]any{"message": "quota exceeded"}},
			wantStatus: "FAILURE",
		},
	}
	for _, key := range []string{"google", "vertex-ai"} {
		source, err := builtinplugins.Source(key)
		require.NoError(t, err)
		plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: key})
		require.NoError(t, err)
		for _, tc := range cases {
			t.Run(key+"/"+tc.name, func(t *testing.T) {
				value, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{}, tc.body)
				require.NoError(t, err)
				encoded, err := common.Marshal(value)
				require.NoError(t, err)
				var result map[string]any
				require.NoError(t, common.Unmarshal(encoded, &result))
				assert.Equal(t, tc.wantStatus, result["status"])
			})
		}
	}
}

// Fork: the same OpenAI video request must retain its billing dimensions
// and completion semantics when the channel changes.
func TestVeoAcrossProviders(t *testing.T) {
	const modelName = "veo-3.1-generate-preview"
	const url = "https://cdn.example/test.mp4"
	for _, key := range []string{"google", "vertex-ai"} {
		t.Run(key, func(t *testing.T) {
			source, err := builtinplugins.Source(key)
			require.NoError(t, err)
			plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: key})
			require.NoError(t, err)
			req := jsplugin.ProtocolRequestContext{
				RouteRequestContext: jsplugin.RouteRequestContext{Body: map[string]any{"kind": "json", "value": map[string]any{"prompt": "sea", "seconds": "6", "size": "1280x720"}}},
				Protocol:            "openai_video", Operation: "create", Model: modelName,
			}
			decoded, err := plugin.CallProtocolDecode(t.Context(), 0, "openai_video", req)
			require.NoError(t, err)
			ctx := map[string]any{"model": modelName, "upstreamModel": modelName, "requestBody": decoded.Result["requestBody"], "action": decoded.Result["action"], "baseUrl": "https://vendor.example", "apiKey": "test", "auth": map[string]any{"projectId": "test"}}
			call := func(method string, args ...any) gjson.Result {
				v, err := plugin.Engine.Call(t.Context(), method, args...)
				require.NoError(t, err)
				raw, err := common.Marshal(v)
				require.NoError(t, err)
				return gjson.ParseBytes(raw)
			}
			request := call("buildSubmitRequest", ctx)
			assert.Equal(t, "sea", request.Get("body.instances.0.prompt").String())
			assert.Equal(t, "6", request.Get("body.parameters.durationSeconds").String())
			assert.Equal(t, "720p", request.Get("body.parameters.resolution").String())
			usage := call("extractUsage", ctx)
			assert.Equal(t, "6", usage.Get("seconds").String())
			assert.Equal(t, "720p", usage.Get("resolution").String())
			assert.Equal(t, gjson.Null, call("extractUsageOnComplete", ctx, nil, map[string]any{}).Type)
			response := map[string]any{"videos": []any{map[string]any{"gcsUri": url}}}
			if key == "google" {
				response = map[string]any{"generateVideoResponse": map[string]any{"generatedSamples": []any{map[string]any{"video": map[string]any{"uri": url}}}}}
			}
			result := call("parseTaskResult", ctx, map[string]any{"name": "operations/test", "done": true, "response": response})
			assert.Equal(t, "SUCCESS", result.Get("status").String())
			assert.Equal(t, "100%", result.Get("progress").String())
			assert.Equal(t, url, result.Get("remoteUrl").String())
		})
	}
}
