package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// MioRouter Account API reconciliation: pulls per-request history from
// GET https://miorouter.com/xt-console/openapi/v1/account/history using a
// read-only Account API key (never a model API key), deduplicates by
// request_id, normalizes mtree/ and Flashvsr model identifiers, and compares
// against quota_data mapped through the channel's model_mapping.

const (
	customMioRouterAccountAPIBase      = "https://miorouter.com/xt-console/openapi/v1/account"
	customMioRouterGlobalAccountKeyOpt = "MioRouterAccountAPIKeySecret"
	customMioRouterPageSize            = 100
	customMioRouterMaxPages            = 1000
	customMioRouterMaxRetries          = 3
)

var (
	mioRouterBillPeriodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

	mioRouterAccountBaseURL = customMioRouterAccountAPIBase
)

func parseMioRouterAPIKeyNames(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, name)
	}
	return out
}

func filterMioRouterHistoryByKeyName(rows []mioRouterHistoryRow, filterNames []string) (filtered []mioRouterHistoryRow, available []string) {
	wanted := make(map[string]struct{}, len(filterNames))
	for _, n := range filterNames {
		wanted[strings.ToLower(n)] = struct{}{}
	}
	seenAvail := map[string]struct{}{}
	for _, row := range rows {
		name := strings.TrimSpace(row.APIKeyName)
		if name != "" {
			if _, exists := seenAvail[name]; !exists {
				seenAvail[name] = struct{}{}
				available = append(available, name)
			}
		}
		if _, ok := wanted[strings.ToLower(name)]; ok {
			filtered = append(filtered, row)
		}
	}
	return filtered, available
}

func maskMioRouterKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "…" + key[len(key)-4:]
}

// AdminGetMioRouterBillCredentials — GET /api/admin/reconciliation/miorouter-credentials?channel_id=<id>
// Reports whether a channel has its own saved MioRouter Account API key without
// exposing the secret value.
func AdminGetMioRouterBillCredentials(c *gin.Context) {
	channelID, _ := strconv.Atoi(strings.TrimSpace(c.Query("channel_id")))
	if channelID <= 0 {
		common.ApiErrorT(c, "Select the channel the bill belongs to")
		return
	}
	saved, err := model.MioChannelCredentials(channelID)
	if err != nil {
		common.ApiErrorT(c, "Could not load billing credentials")
		return
	}
	hint := ""
	if saved.Key != "" {
		hint = maskMioRouterKeyHint(saved.Key)
	}
	common.ApiSuccess(c, gin.H{"configured": saved.Key != "", "key_hint": hint, "api_key_name": saved.Name})
}

// AdminDeleteMioRouterBillCredentials — DELETE /api/admin/reconciliation/miorouter-credentials?channel_id=<id>
func AdminDeleteMioRouterBillCredentials(c *gin.Context) {
	channelID, _ := strconv.Atoi(strings.TrimSpace(c.Query("channel_id")))
	if channelID <= 0 {
		common.ApiErrorT(c, "Select the channel the bill belongs to")
		return
	}
	if err := model.StoreMioCredentials(channelID, nil, model.MioCredentials{}); err != nil {
		common.ApiErrorT(c, "Could not update billing credentials")
		return
	}
	common.ApiSuccess(c, gin.H{"configured": false})
}

type mioRouterHistoryUsage struct {
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	TotalTokens         int64   `json:"total_tokens"`
	InputImageCount     int64   `json:"input_image_count"`
	OutputImageCount    int64   `json:"output_image_count"`
	OutputResolution    string  `json:"output_resolution"`
	InputVideoDuration  float64 `json:"input_video_duration"`
	OutputVideoDuration float64 `json:"output_video_duration"`
	TotalDuration       float64 `json:"total_duration"`
}

type mioRouterHistoryRow struct {
	RequestID  string                `json:"request_id"`
	Model      string                `json:"model"`
	Status     *string               `json:"status"`
	StatusCode int                   `json:"status_code"`
	CreatedAt  string                `json:"created_at"`
	Amount     string                `json:"amount"`
	Currency   string                `json:"currency"`
	APIKeyName string                `json:"api_key_name"`
	Usage      mioRouterHistoryUsage `json:"usage"`
}

type mioRouterHistoryResp struct {
	Data     []mioRouterHistoryRow `json:"data"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	Total    int                   `json:"total"`
	Timezone string                `json:"timezone"`
	Error    *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func mioRouterMonthBoundsUTC(period string) (time.Time, time.Time, error) {
	start, err := time.ParseInLocation("2006-01", period, time.UTC)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid billing period %q", period)
	}
	end := start.AddDate(0, 1, 0).Add(-time.Millisecond)
	return start, end, nil
}

func mioRouterRetryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 2 * time.Second
	}
	if secs, err := strconv.Atoi(header); err == nil && secs > 0 {
		return min(time.Duration(secs)*time.Second, 30*time.Second)
	}
	if t, err := http.ParseTime(header); err == nil {
		if d := time.Until(t); d > 0 {
			return min(d, 30*time.Second)
		}
	}
	return 2 * time.Second
}

func fetchMioRouterHistoryPage(ctx context.Context, client *http.Client, apiKey string, from, to time.Time, page int) (*mioRouterHistoryResp, error) {
	q := url.Values{}
	q.Set("from", from.UTC().Format("2006-01-02T15:04:05.000Z"))
	q.Set("to", to.UTC().Format("2006-01-02T15:04:05.000Z"))
	q.Set("page", strconv.Itoa(page))
	q.Set("page_size", strconv.Itoa(customMioRouterPageSize))
	endpoint := strings.TrimRight(mioRouterAccountBaseURL, "/") + "/history?" + q.Encode()

	for attempt := range customMioRouterMaxRetries {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Accept", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < customMioRouterMaxRetries-1 {
			wait := mioRouterRetryAfter(resp.Header.Get("Retry-After"))
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("MioRouter HTTP %d", resp.StatusCode)
		}
		parsed := mioRouterHistoryResp{Total: -1}
		if len(body) > 16<<20 || common.Unmarshal(body, &parsed) != nil || parsed.Error != nil || parsed.Data == nil || parsed.Page != page || parsed.PageSize != customMioRouterPageSize || parsed.Total < 0 || (parsed.Timezone != "" && parsed.Timezone != "UTC") {
			return nil, errors.New("invalid MioRouter history page")
		}
		remaining := parsed.Total - (page-1)*customMioRouterPageSize
		if len(parsed.Data) != min(customMioRouterPageSize, remaining) {
			return nil, errors.New("incomplete MioRouter history page")
		}
		for _, row := range parsed.Data {
			when, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(row.CreatedAt))
			if err != nil || when.Before(from) || !when.Before(to.Add(time.Millisecond)) || strings.TrimSpace(row.Model) == "" || strings.TrimSpace(row.RequestID) == "" || row.Currency != "USD" {
				return nil, errors.New("invalid MioRouter history row")
			}
		}
		return &parsed, nil
	}
	return nil, errors.New("MioRouter Account API rate limit exceeded")
}

func fetchMioRouterHistoryRange(ctx context.Context, client *http.Client, apiKey string, from, to time.Time, seen map[string]struct{}, out *[]mioRouterHistoryRow) error {
	first, err := fetchMioRouterHistoryPage(ctx, client, apiKey, from, to, 1)
	if err != nil {
		return err
	}
	// If the range exceeds the API's pagination cap (1000 * 100 = 100,000 rows),
	// split into halves down to a 1-hour window.
	if first.Total > customMioRouterMaxPages*customMioRouterPageSize {
		if to.Sub(from) <= time.Hour {
			return errors.New("MioRouter history exceeds pagination limit")
		}
		mid := from.Add(to.Sub(from) / 2).Truncate(time.Second)
		if err := fetchMioRouterHistoryRange(ctx, client, apiKey, from, mid, seen, out); err != nil {
			return err
		}
		return fetchMioRouterHistoryRange(ctx, client, apiKey, mid.Add(time.Millisecond), to, seen, out)
	}
	appendUnique := func(rows []mioRouterHistoryRow) {
		for _, r := range rows {
			id := strings.TrimSpace(r.RequestID)
			if id != "" {
				if _, exists := seen[id]; exists {
					continue
				}
				seen[id] = struct{}{}
			}
			*out = append(*out, r)
		}
	}
	appendUnique(first.Data)
	totalPages := (first.Total + customMioRouterPageSize - 1) / customMioRouterPageSize

	for page := 2; page <= totalPages; page++ {
		resp, err := fetchMioRouterHistoryPage(ctx, client, apiKey, from, to, page)
		if err != nil {
			return err
		}
		if resp.Total != first.Total {
			return errors.New("MioRouter history changed during pagination")
		}
		appendUnique(resp.Data)
	}
	return nil
}

func normalizeMioRouterBillModel(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "/vendors/") {
		parts := strings.Split(strings.TrimPrefix(trimmed, "/"), "/")
		if len(parts) >= 4 && parts[0] == "vendors" && parts[1] == "mtree" && parts[3] == "v1" && parts[2] != "" {
			trimmed = parts[2]
		}
	}
	if rest, ok := strings.CutPrefix(trimmed, "mtree/"); ok && rest != "" {
		trimmed = rest
	}
	if strings.EqualFold(trimmed, "flashvsr") {
		return "flashvsr"
	}
	return trimmed
}

func buildMioRouterModelKey(channels []*model.Channel) func(string) string {
	canonicalByFold := map[string]string{}
	for name := range fetchCustomMioRouterVendorPrices() {
		norm := normalizeMioRouterBillModel(name)
		canonicalByFold[strings.ToLower(norm)] = norm
	}
	for _, ch := range channels {
		if ch == nil {
			continue
		}
		raw := ch.GetModelMapping()
		if raw == "" || raw == "{}" {
			continue
		}
		mapping := map[string]string{}
		if err := common.UnmarshalJsonStr(raw, &mapping); err != nil {
			continue
		}
		for _, target := range mapping {
			norm := normalizeMioRouterBillModel(target)
			if norm == "" {
				continue
			}
			lower := strings.ToLower(norm)
			if _, exists := canonicalByFold[lower]; !exists {
				canonicalByFold[lower] = norm
			}
		}
	}
	return func(name string) string {
		norm := normalizeMioRouterBillModel(name)
		if canonical, ok := canonicalByFold[strings.ToLower(norm)]; ok {
			return canonical
		}
		return norm
	}
}

func mioRouterHistoryToBillEntries(rows []mioRouterHistoryRow) ([]model.UpstreamBillEntry, error) {
	entries := make([]model.UpstreamBillEntry, 0, len(rows))
	for _, row := range rows {
		amount, err := decimal.NewFromString(strings.TrimSpace(row.Amount))
		if err != nil || amount.IsNegative() {
			return nil, errors.New("invalid amount")
		}
		cost, _ := amount.Float64()
		status := ""
		if row.Status != nil {
			status = strings.ToUpper(strings.TrimSpace(*row.Status))
		}
		// Skip failed/rejected/canceled requests that incurred no charge so
		// they do not inflate request counts compared to quota_data.
		if status != "SUCCEEDED" && cost <= 0 {
			continue
		}
		when, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(row.CreatedAt))
		if err != nil {
			return nil, err
		}
		entry := model.UpstreamBillEntry{
			Wall:             when.UTC().Unix(),
			Model:            row.Model,
			PromptTokens:     row.Usage.InputTokens,
			CompletionTokens: row.Usage.OutputTokens,
			Cost:             cost,
			Requests:         1,
		}
		// Prefer total_duration (metered seconds) when present; fall back to
		// output_video_duration. Never sum duration and input_video_duration.
		switch {
		case row.Usage.TotalDuration > 0:
			entry.UsageUnit = model.UsageUnitSecond
			entry.UsageAmount = int64(row.Usage.TotalDuration + 0.5)
		case row.Usage.OutputVideoDuration > 0:
			entry.UsageUnit = model.UsageUnitSecond
			entry.UsageAmount = int64(row.Usage.OutputVideoDuration + 0.5)
		case row.Usage.OutputImageCount > 0:
			entry.UsageUnit = model.UsageUnitImage
			entry.UsageAmount = row.Usage.OutputImageCount
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// AdminCompareMioRouterBill — POST /api/admin/reconciliation/miorouter-bill
// {channel_id, period "YYYY-MM", bill_tz_offset?, account_api_key?, api_key_name?, save_credentials?}.
// Pulls per-request history from MioRouter Account API and compares against
// all platform channels sharing that MioRouter account. When api_key_name is
// set (single name or comma-separated list), rows are filtered to matching
// MioRouter model API key names (case-insensitive). Model names on both
// sides are normalized through each channel's model_mapping plus MioRouter's
// mtree/ and Flashvsr canonicalization.
func AdminCompareMioRouterBill(c *gin.Context) {
	var req struct {
		ChannelId       int    `json:"channel_id"`
		Period          string `json:"period"`
		BillTzOffset    *int   `json:"bill_tz_offset"`
		AccountAPIKey   string `json:"account_api_key"`
		APIKeyName      string `json:"api_key_name"`
		SaveCredentials bool   `json:"save_credentials"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorT(c, "Select the channel the bill belongs to")
		return
	}
	if !mioRouterBillPeriodRe.MatchString(req.Period) {
		common.ApiErrorT(c, "Billing period must be YYYY-MM")
		return
	}
	if req.BillTzOffset != nil && *req.BillTzOffset != 0 {
		common.ApiErrorT(c, "Invalid bill time zone")
		return
	}
	channel, err := model.GetChannelById(req.ChannelId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if model.IsByokChannel(req.ChannelId) {
		common.ApiErrorT(c, "The bill can only be compared with a platform channel")
		return
	}
	saved, err := model.MioChannelCredentials(req.ChannelId)
	if err != nil {
		common.ApiErrorT(c, "Could not load billing credentials")
		return
	}
	next := saved
	if k := strings.TrimSpace(req.AccountAPIKey); k != "" {
		next.Key = k
	}
	if n := strings.TrimSpace(req.APIKeyName); n != "" {
		next.Name = n
	}
	rawKeyName := next.Name
	apiKey := next.Key
	if apiKey == "" {
		common.OptionMapRWMutex.RLock()
		apiKey = strings.TrimSpace(common.OptionMap[customMioRouterGlobalAccountKeyOpt])
		common.OptionMapRWMutex.RUnlock()
	}
	if apiKey == "" {
		common.ApiErrorT(c, "Enter a MioRouter Account API key (read-only) for this channel")
		return
	}
	from, to, err := mioRouterMonthBoundsUTC(req.Period)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 30 * time.Second}
	seen := map[string]struct{}{}
	var rows []mioRouterHistoryRow
	if err := fetchMioRouterHistoryRange(ctx, client, apiKey, from, to, seen, &rows); err != nil {
		common.ApiErrorT(c, "Could not retrieve complete MioRouter history")
		return
	}
	filterNames := parseMioRouterAPIKeyNames(rawKeyName)
	billScope := "account"
	if len(filterNames) > 0 {
		var available []string
		rows, available = filterMioRouterHistoryByKeyName(rows, filterNames)
		billScope = "channel_key"
		if len(rows) == 0 {
			common.ApiErrorT(c, "No MioRouter records for {{name}}. Available names: {{names}}", map[string]any{"name": rawKeyName, "names": strings.Join(available, ", ")})
			return
		}
	}
	entries, err := mioRouterHistoryToBillEntries(rows)
	if err != nil {
		common.ApiErrorT(c, "Could not retrieve complete MioRouter history")
		return
	}
	if len(entries) == 0 {
		common.ApiErrorT(c, "The MioRouter Account API returned no billable records for this period")
		return
	}
	sameAccount, err := model.UpstreamAccountChannels(req.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	channels := make([]*model.Channel, 0, 1+len(sameAccount))
	channels = append(channels, channel)
	for _, id := range sameAccount {
		if other, err := model.GetChannelById(id, false); err == nil && other != nil {
			channels = append(channels, other)
		}
	}
	// MioRouter Account API timestamps are always UTC.

	report, err := model.CompareUpstreamBillPeriod(req.ChannelId, entries, from.Unix(), to.Unix(), buildMioRouterModelKey(channels), sameAccount...)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if req.SaveCredentials && next != saved {
		if err := model.StoreMioCredentials(req.ChannelId, &saved, next); err != nil {
			common.ApiErrorT(c, "Could not update billing credentials")
			return
		}
	}
	report.BillSource = "miorouter"
	report.BillScope = billScope
	if len(filterNames) > 0 {
		report.BillSplitItems = filterNames
	}
	common.ApiSuccess(c, report)
}
