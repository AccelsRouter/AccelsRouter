package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
)

const (
	usageBodyLimit = 2 << 20
	usageBodyTTL   = time.Hour
	usageBodySlots = 512

	// Sampling budget for streamed responses. Payloads are kept raw until a
	// worker decodes them, so the byte cap bounds memory, not just event count.
	usageBodySampleEvents = 8
	usageBodySampleLines  = 24
	usageBodySampleBytes  = 128 << 10

	// Recording budget. Captured payloads are held in memory between the relay
	// goroutine and the workers, so the queue is bounded by both depth and bytes.
	usageBodyWorkers    = 2
	usageBodyQueueDepth = 128
	usageBodyQueueBytes = 64 << 20

	// Longest identifier kept verbatim; anything longer becomes a length marker.
	usageBodyValueLimit = 128
)

// UsageBodySummary contains sampled body structures with content and credentials masked.
type UsageBodySummary struct {
	ContentType string `json:"content_type"`
	Bytes       int64  `json:"bytes"`
	Structure   any    `json:"structure,omitempty"`
	Omitted     string `json:"omitted,omitempty"`
}

type UsageBodyRecord struct {
	Request  UsageBodySummary `json:"request"`
	Response UsageBodySummary `json:"response"`
	Status   int              `json:"status"`
}

type usageBodyEntry struct {
	record  UsageBodyRecord
	expires time.Time
}

var usageBodyCache = struct {
	sync.Mutex
	entries map[string]usageBodyEntry
}{entries: make(map[string]usageBodyEntry)}

// UsageBodyCapture observes bytes without changing request reads or response writes.
// SSE lines are processed independently, so a long stream never becomes one buffer.
type UsageBodyCapture struct {
	contentType string
	bytes       int64
	buffer      []byte
	lineSkipped bool
	samples     [][]byte
	sampleSeen  map[string]bool
	sampleBytes int
	skipped     int
	done        bool
}

func NewUsageBodyCapture(contentType string) *UsageBodyCapture {
	capture := &UsageBodyCapture{}
	capture.SetContentType(contentType)
	return capture
}

func (capture *UsageBodyCapture) SetContentType(contentType string) {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		capture.contentType = ""
		return
	}
	capture.contentType = strings.ToLower(mediaType)
}

func usageBinaryBody(contentType string) bool {
	return strings.HasPrefix(contentType, "image/") || strings.HasPrefix(contentType, "audio/") || strings.HasPrefix(contentType, "video/") || strings.Contains(contentType, "octet-stream") || strings.Contains(contentType, "multipart/")
}

func (capture *UsageBodyCapture) Write(data []byte) (int, error) {
	capture.bytes += int64(len(data))
	if usageBinaryBody(capture.contentType) {
		return len(data), nil
	}
	if strings.Contains(strings.ToLower(capture.contentType), "text/event-stream") {
		capture.captureEvents(data)
		return len(data), nil
	}
	if remaining := usageBodyLimit - len(capture.buffer); remaining > 0 {
		capture.buffer = append(capture.buffer, data[:min(len(data), remaining)]...)
	}
	return len(data), nil
}

func (capture *UsageBodyCapture) captureEvents(data []byte) {
	for len(data) > 0 {
		index := bytes.IndexByte(data, '\n')
		part := data
		if index >= 0 {
			part = data[:index]
		}
		if !capture.lineSkipped {
			if len(capture.buffer)+len(part) > 64<<10 {
				capture.buffer = nil
				capture.lineSkipped = true
			} else {
				capture.buffer = append(capture.buffer, part...)
			}
		}
		if index < 0 {
			return
		}
		capture.finishEventLine()
		data = data[index+1:]
	}
}

func (capture *UsageBodyCapture) finishEventLine() {
	defer func() { capture.buffer = capture.buffer[:0]; capture.lineSkipped = false }()
	if capture.lineSkipped {
		capture.skipped++
		return
	}
	line := bytes.TrimSpace(capture.buffer)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	payload := bytes.TrimSpace(line[5:])
	if bytes.Equal(payload, []byte("[DONE]")) {
		capture.done = true
		return
	}
	// Sampling stays cheap for the relay goroutine: the payload is copied and
	// de-duplicated by raw bytes, and decoded later on the recording worker.
	if len(capture.samples) >= usageBodySampleLines || capture.sampleBytes+len(payload) > usageBodySampleBytes {
		capture.skipped++
		return
	}
	if capture.sampleSeen == nil {
		capture.sampleSeen = make(map[string]bool)
	}
	key := string(payload)
	if capture.sampleSeen[key] {
		return
	}
	capture.sampleSeen[key] = true
	capture.samples = append(capture.samples, bytes.Clone(payload))
	capture.sampleBytes += len(payload)
}

// sampleStructures decodes the sampled payloads and keeps one entry per distinct
// structure. It runs on the recording worker, never on the relay goroutine.
func (capture *UsageBodyCapture) sampleStructures() []any {
	events := make([]any, 0, len(capture.samples))
	seen := make(map[string]struct{}, len(capture.samples))
	for _, sample := range capture.samples {
		structure, err := usageJSONStructure(sample)
		if err != nil {
			capture.skipped++
			continue
		}
		encoded, err := json.Marshal(structure)
		if err != nil {
			capture.skipped++
			continue
		}
		if _, duplicated := seen[string(encoded)]; duplicated {
			continue
		}
		if len(events) >= usageBodySampleEvents {
			capture.skipped++
			continue
		}
		seen[string(encoded)] = struct{}{}
		events = append(events, structure)
	}
	return events
}

func (capture *UsageBodyCapture) Summary() UsageBodySummary {
	result := UsageBodySummary{ContentType: capture.contentType, Bytes: capture.bytes}
	if strings.Contains(strings.ToLower(capture.contentType), "text/event-stream") {
		if len(capture.buffer) > 0 || capture.lineSkipped {
			capture.finishEventLine()
		}
		result.Structure = map[string]any{"sampled_events": capture.sampleStructures(), "omitted_events": capture.skipped, "done": capture.done}
		return result
	}
	if capture.bytes == 0 {
		result.Omitted = "empty"
		return result
	}
	if capture.bytes > usageBodyLimit {
		result.Omitted = "size_limit"
		return result
	}
	contentType := strings.ToLower(capture.contentType)
	if usageBinaryBody(contentType) {
		result.Omitted = "binary"
		return result
	}
	structure, err := usageJSONStructure(capture.buffer)
	if err != nil {
		result.Omitted = "non_json"
		return result
	}
	result.Structure = structure
	return result
}

func usageJSONStructure(data []byte) (any, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON suffix")
	}
	nodes := 0
	return usageValueStructure(value, 0, &nodes, ""), nil
}

// usageValueStructure keeps values that are useful for debugging (model names,
// token counts, flags, ids, status codes) and masks only user content and
// credentials. Masking is field-name based: prompt and file payloads become a
// length marker, while the surrounding structure stays fully visible.
func usageValueStructure(value any, depth int, nodes *int, field string) any {
	(*nodes)++
	if depth > 8 || *nodes > 600 {
		return "<structure omitted>"
	}
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		result := make(map[string]any)
		for index, key := range keys {
			if index >= 50 || *nodes > 600 {
				result["<fields omitted>"] = len(keys) - index
				break
			}
			name := key
			if len(name) > 128 {
				name = "<field name omitted>"
			}
			if usageSensitiveField(key) {
				result[name] = "<redacted>"
				continue
			}
			result[name] = usageValueStructure(typed[key], depth+1, nodes, key)
		}
		return result
	case []any:
		result := make([]any, 0, min(len(typed), 3))
		for index := 0; index < min(len(typed), 2); index++ {
			result = append(result, usageValueStructure(typed[index], depth+1, nodes, field))
		}
		if len(typed) > 2 {
			result = append(result, fmt.Sprintf("<%d items omitted>", len(typed)-2))
		}
		return result
	case string:
		if usageContentField(field) || len(typed) > usageBodyValueLimit {
			return fmt.Sprintf("<text %d chars>", len(typed))
		}
		return typed
	case json.Number:
		return typed
	case bool:
		return typed
	case nil:
		return nil
	default:
		return "<value omitted>"
	}
}

func usageNormalizeField(key string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
}

func usageSensitiveField(key string) bool {
	normalized := usageNormalizeField(key)
	for _, part := range []string{"authorization", "apikey", "password", "secret", "cookie", "accesstoken", "refreshtoken", "credential"} {
		if strings.Contains(normalized, part) {
			return true
		}
	}
	return false
}

// usageContentField reports the text payload field names that must never be
// stored: prompts and message text. Everything else keeps its value and is only
// bounded by usageBodyValueLimit. Token counters such as text_tokens or
// prompt_tokens are deliberately absent.
func usageContentField(key string) bool {
	switch usageNormalizeField(key) {
	case "text", "content", "contents", "prompt", "system", "instruction", "instructions",
		"input", "outputtext", "completion", "completions", "arguments":
		return true
	}
	return false
}

func StoreUsageBodyRecord(requestID string, record UsageBodyRecord) {
	if requestID == "" || len(requestID) > 128 {
		return
	}
	data, err := json.Marshal(record)
	if err != nil {
		return
	}
	if len(data) > 96<<10 {
		record.Response.Structure = nil
		record.Response.Omitted = "size_limit"
		data, err = json.Marshal(record)
		if err != nil {
			return
		}
	}
	if len(data) > 96<<10 {
		record.Request.Structure = nil
		record.Request.Omitted = "size_limit"
		data, err = json.Marshal(record)
		if err != nil {
			return
		}
	}
	if common.RedisEnabled && common.RDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		// Do not log the value through the generic Redis helpers.
		_ = common.RDB.Set(ctx, "wspn:dev:usage-body:"+requestID, data, usageBodyTTL).Err()
		return
	}
	usageBodyCache.Lock()
	defer usageBodyCache.Unlock()
	now := time.Now()
	for key, entry := range usageBodyCache.entries {
		if !entry.expires.After(now) {
			delete(usageBodyCache.entries, key)
		}
	}
	if len(usageBodyCache.entries) >= usageBodySlots {
		var oldest string
		var expires time.Time
		for key, entry := range usageBodyCache.entries {
			if oldest == "" || entry.expires.Before(expires) {
				oldest, expires = key, entry.expires
			}
		}
		delete(usageBodyCache.entries, oldest)
	}
	usageBodyCache.entries[requestID] = usageBodyEntry{record: record, expires: now.Add(usageBodyTTL)}
}

// BufferedBytes reports how much captured payload a summary still has to scan.
func (capture *UsageBodyCapture) BufferedBytes() int64 {
	if capture == nil {
		return 0
	}
	return int64(len(capture.buffer) + capture.sampleBytes)
}

// usageBodyJob owns a request/response capture pair until it is summarised.
type usageBodyJob struct {
	requestID string
	request   *UsageBodyCapture
	response  *UsageBodyCapture
	status    int
	size      int64
}

var (
	usageBodyQueue      chan usageBodyJob
	usageBodyQueuedByte int64
	usageBodyStartOnce  sync.Once
)

// RecordUsageBodyAsync takes ownership of both captures and records them on a
// worker goroutine.
//
// Structure building (JSON decoding plus tree walking on up to 2 MiB per body)
// and the Redis write used to run on the relay goroutine right after the
// response finished, so diagnostics could add tens of milliseconds of CPU and,
// on a slow Redis, up to one second per relayed request. Callers now pay only
// for an atomic add and a channel send, and the relay never blocks on them.
//
// Recording is best effort by design: when the queue is full or the buffered
// payload budget is exhausted the record is dropped, and records still queued
// during shutdown are lost. Diagnostics must never back-pressure real traffic.
func RecordUsageBodyAsync(requestID string, request, response *UsageBodyCapture, status int) {
	if requestID == "" || len(requestID) > 128 || (request == nil && response == nil) {
		return
	}
	startUsageBodyWorkers()
	job := usageBodyJob{requestID: requestID, request: request, response: response, status: status}
	job.size = request.BufferedBytes() + response.BufferedBytes()
	if atomic.AddInt64(&usageBodyQueuedByte, job.size) > usageBodyQueueBytes {
		atomic.AddInt64(&usageBodyQueuedByte, -job.size)
		return
	}
	select {
	case usageBodyQueue <- job:
	default:
		atomic.AddInt64(&usageBodyQueuedByte, -job.size)
	}
}

func startUsageBodyWorkers() {
	usageBodyStartOnce.Do(func() {
		usageBodyQueue = make(chan usageBodyJob, usageBodyQueueDepth)
		for index := 0; index < usageBodyWorkers; index++ {
			go usageBodyWorker()
		}
	})
}

func usageBodyWorker() {
	for job := range usageBodyQueue {
		storeUsageBodyJob(job)
		atomic.AddInt64(&usageBodyQueuedByte, -job.size)
	}
}

func storeUsageBodyJob(job usageBodyJob) {
	// A malformed capture must never take a shared worker down.
	defer func() { _ = recover() }()
	record := UsageBodyRecord{Status: job.status}
	if job.request != nil {
		record.Request = job.request.Summary()
	}
	if job.response != nil {
		record.Response = job.response.Summary()
	}
	StoreUsageBodyRecord(job.requestID, record)
}

func GetUsageBodyRecord(ctx context.Context, requestID string) (*UsageBodyRecord, error) {
	if common.RedisEnabled && common.RDB != nil {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		data, err := common.RDB.Get(ctx, "wspn:dev:usage-body:"+requestID).Bytes()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				return nil, nil
			}
			return nil, err
		}
		var record UsageBodyRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, err
		}
		return &record, nil
	}
	usageBodyCache.Lock()
	defer usageBodyCache.Unlock()
	entry, ok := usageBodyCache.entries[requestID]
	if !ok || !entry.expires.After(time.Now()) {
		delete(usageBodyCache.entries, requestID)
		return nil, nil
	}
	return &entry.record, nil
}
