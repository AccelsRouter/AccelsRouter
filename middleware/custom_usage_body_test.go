package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsageBodyStructurePrivacyAndLimits(t *testing.T) {
	capture := service.NewUsageBodyCapture("application/json; charset=utf-8")
	payload := `{"model":"private-model","api_key":"private-key","messages":[{"role":"user","content":"private-prompt"},{"role":"assistant","content":"private-output"},{"role":"user","content":"other"}],"id_token":123,"sessionToken":true,"private_key":{"model":"private"},"bearer":"private","temperature":0,"stream":false,"metadata":null}`
	n, err := capture.Write([]byte(payload))
	require.NoError(t, err)
	assert.Equal(t, len(payload), n)
	summary := capture.Summary()
	assert.Equal(t, "application/json", summary.ContentType)
	assert.Equal(t, int64(len(payload)), summary.Bytes)
	data, err := common.Marshal(summary.Structure)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "private-prompt")
	assert.NotContains(t, string(data), "private-output")
	assert.NotContains(t, string(data), "private-key")
	var fields map[string]any
	require.NoError(t, common.Unmarshal(data, &fields))
	assert.Equal(t, "<redacted>", fields["api_key"])
	// Diagnostics keep non-content values so request/response can be reconciled.
	assert.Equal(t, "private-model", fields["model"])
	assert.Equal(t, float64(0), fields["temperature"])
	assert.Equal(t, false, fields["stream"])
	assert.Nil(t, fields["metadata"])
	for _, key := range []string{"id_token", "sessionToken", "private_key", "bearer"} {
		assert.Equal(t, "<redacted>", fields[key])
	}
	messages := fields["messages"].([]any)
	assert.Len(t, messages, 3)
	first := messages[0].(map[string]any)
	assert.Equal(t, "user", first["role"])
	assert.Equal(t, "<text 14 chars>", first["content"])
	assert.Equal(t, "<1 items omitted>", messages[2])

	for _, tc := range []struct{ media, payload string }{
		{"application/json", `{"reasoning_content":"private-reasoning","thinking":"private-notes","metadata":{"model":"private-nested"},"file_data":"private-upload","custom":"private-data","usage":{"total_tokens":9007199254740993}}`},
		{"text/event-stream", "data: " + `{"type":"response.output_text.delta","delta":"private-reply","usage":{"total_tokens":9007199254740993}}` + "\n\n"},
	} {
		body := service.NewUsageBodyCapture(tc.media)
		_, err := body.Write([]byte(tc.payload))
		require.NoError(t, err)
		encoded, err := common.Marshal(body.Summary().Structure)
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "private-")
		assert.Contains(t, string(encoded), `"total_tokens":9007199254740993`)
	}
	multiple := service.NewUsageBodyCapture("application/json")
	_, err = multiple.Write([]byte(`{} {}`))
	require.NoError(t, err)
	assert.Equal(t, "non_json", multiple.Summary().Omitted)

	binary := service.NewUsageBodyCapture("image/png")
	_, err = binary.Write([]byte("private-image"))
	require.NoError(t, err)
	assert.Equal(t, "binary", binary.Summary().Omitted)
	assert.Nil(t, binary.Summary().Structure)
	large := service.NewUsageBodyCapture("application/json")
	_, err = large.Write([]byte(strings.Repeat("x", (2<<20)+1)))
	require.NoError(t, err)
	assert.Equal(t, "size_limit", large.Summary().Omitted)
	invalid := service.NewUsageBodyCapture("text/plain")
	_, err = invalid.Write([]byte("private-error"))
	require.NoError(t, err)
	assert.Equal(t, "non_json", invalid.Summary().Omitted)
}

func TestUsageBodyOptInAfterEarlyRead(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body := service.NewUsageBodyCapture("application/json")
	reader := &usageBodyReader{ReadCloser: io.NopCloser(strings.NewReader(`private{"stream":true}`)), capture: body, context: c}
	_, err := io.ReadFull(reader, make([]byte, 7))
	require.NoError(t, err)
	c.Set(common.UsageBodyDebugKey, true)
	_, err = io.ReadAll(reader)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"stream": true}, body.Summary().Structure)
}

func TestUsageBodyMiddlewarePreservesHTTPAndStream(t *testing.T) {
	redisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = redisEnabled })
	requestBody := `{"model":"private-model","messages":[{"content":"private-input"}]}`
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "json", true: "stream"}[stream], func(t *testing.T) {
			requestID := common.NewRequestId()
			response := `{"choices":[{"message":{"content":"private-output"}}]}`
			if stream {
				response = "data: {\"choices\":[{\"delta\":{\"content\":\"private-output\"}}]}\r\n\r\ndata: {\"usage\":{\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"
			}
			engine := gin.New()
			engine.Use(UsageBodyStructure())
			engine.POST("/v1/chat/completions", func(c *gin.Context) {
				c.Set("id", 1)
				c.Set("token_id", 1)
				c.Set(common.UsageBodyDebugKey, true)
				c.Set(common.RequestIdKey, requestID)
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				assert.Equal(t, requestBody, string(body))
				c.Header("Content-Type", "application/json")
				if stream {
					c.Header("Content-Type", "text/event-stream")
				}
				for _, part := range []string{response[:7], response[7:]} {
					_, err := c.Writer.WriteString(part)
					require.NoError(t, err)
					c.Writer.Flush()
				}
			})
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(requestBody))
			request.Header.Set("Content-Type", "application/json")
			engine.ServeHTTP(recorder, request)
			assert.Equal(t, response, recorder.Body.String())
			assert.Equal(t, http.StatusOK, recorder.Code)
			// Recording is asynchronous, so wait for the worker instead of
			// assuming the record is visible as soon as the handler returns.
			var record *service.UsageBodyRecord
			require.Eventually(t, func() bool {
				stored, err := service.GetUsageBodyRecord(context.Background(), requestID)
				if err != nil {
					return false
				}
				record = stored
				return stored != nil
			}, 5*time.Second, 10*time.Millisecond)
			encoded, err := common.Marshal(record)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), "private-input")
			assert.NotContains(t, string(encoded), "private-output")
			if stream {
				assert.Contains(t, string(encoded), "sampled_events")
				assert.Contains(t, string(encoded), "completion_tokens")
				assert.Contains(t, string(encoded), `"done":true`)
			}
		})
	}
}
