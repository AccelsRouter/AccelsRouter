package middleware

import (
	"io"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type usageBodyReader struct {
	io.ReadCloser
	capture *service.UsageBodyCapture
	context *gin.Context
	checked bool
	enabled bool
}

// recording resolves the per-key diagnostics flag once. TokenAuth sets it after
// this middleware is registered but before any handler reads the body, so a
// per-chunk gin context lookup would only add lock traffic to every relayed read.
func (reader *usageBodyReader) recording() bool {
	if !reader.checked {
		reader.checked = true
		reader.enabled = reader.context.GetBool(common.UsageBodyDebugKey)
	}
	return reader.enabled
}

func (reader *usageBodyReader) Read(data []byte) (int, error) {
	n, err := reader.ReadCloser.Read(data)
	if n > 0 && reader.recording() {
		_, _ = reader.capture.Write(data[:n])
	}
	return n, err
}

type usageBodyWriter struct {
	gin.ResponseWriter
	capture     *service.UsageBodyCapture
	context     *gin.Context
	contentType string
	checked     bool
	enabled     bool
}

func (writer *usageBodyWriter) recording() bool {
	if !writer.checked {
		writer.checked = true
		writer.enabled = writer.context.GetBool(common.UsageBodyDebugKey)
	}
	return writer.enabled
}

func (writer *usageBodyWriter) Write(data []byte) (int, error) {
	n, err := writer.ResponseWriter.Write(data)
	if n > 0 && writer.recording() {
		// Parse the header only when it changes; streaming responses write
		// thousands of chunks under a single Content-Type.
		if contentType := writer.Header().Get("Content-Type"); contentType != writer.contentType {
			writer.contentType = contentType
			writer.capture.SetContentType(contentType)
		}
		_, _ = writer.capture.Write(data[:n])
	}
	return n, err
}

func (writer *usageBodyWriter) WriteString(data string) (int, error) {
	return writer.Write([]byte(data))
}

func (writer *usageBodyWriter) ReadFrom(reader io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{writer}, reader)
}

// UsageBodyStructure observes client-facing HTTP bodies, not upstream secrets.
// Embedded writer methods preserve Flush, CloseNotify, Hijack and Push behavior.
func UsageBodyStructure() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		relayPath := strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/v1beta/") || strings.HasPrefix(path, "/pg/") || strings.HasPrefix(path, "/mj/")
		if !relayPath || strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
			c.Next()
			return
		}
		request := service.NewUsageBodyCapture(c.GetHeader("Content-Type"))
		if c.Request.Body != nil {
			body := c.Request.Body
			c.Request.Body = &usageBodyReader{ReadCloser: body, capture: request, context: c}
		}
		response := service.NewUsageBodyCapture("")
		original := c.Writer
		c.Writer = &usageBodyWriter{ResponseWriter: original, capture: response, context: c}
		defer func() { c.Writer = original }()
		c.Next()
		// Record only requests attributed to an authenticated relay caller.
		if c.GetInt("id") <= 0 || c.GetInt("token_id") <= 0 || !c.GetBool(common.UsageBodyDebugKey) {
			return
		}
		// Hand both captures to the worker pool: structure building and the Redis
		// write must not run on the relay goroutine. Ownership transfers here, so
		// the captures are never touched again by this request.
		service.RecordUsageBodyAsync(c.GetString(common.RequestIdKey), request, response, original.Status())
	}
}
