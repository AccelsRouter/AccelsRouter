package router

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMioRouterPluginContractsAndPricingSchemas(t *testing.T) {
	plugin, found := jsplugin.DefaultRegistry.Get("miorouter")
	require.True(t, found, "miorouter built-in plugin must be registered")
	assert.True(t, plugin.Meta.HasTaskPart())
	assert.True(t, plugin.Meta.HasProviderPart())

	taskModels := []string{
		"Berry1.0", "Berry1.0_SD", "Berry1.0_HD", "Berry1.0_FHD",
		"Berry1.0_Turbo", "Berry1.0_SD_Turbo", "Berry1.0_HD_Turbo", "Berry1.0_FHD_Turbo",
		"Strawberry1.0", "Strawberry1.0_SD", "Strawberry1.0_HD", "Strawberry1.0_FHD",
		"Strawberry1.0_Turbo", "Strawberry1.0_SD_Turbo", "Strawberry1.0_HD_Turbo", "Strawberry1.0_FHD_Turbo",
		"Berry0.2_i2v_pro", "Berry0.2_i2v_lora", "Berry0.7_i2v_pro",
		"Berry0.7_i2v", "Berry0.7", "Berry0.6_i2v_flash", "Berry0.7_videoedit", "Berry0.5_i2v_preview",
		"Blueberry1.1", "W_animate", "flashvsr",
		"Zimage2.0_pro", "Zimage1.0_pro", "Quenepa_image_edit_pro", "Quenepa_image_edit2.1_pro",
		"Faces_swap", "Head_swap",
		"Quenepa_image_3.0", "Quenepa_image_3.0_pro",
		"Quenepa-Image-2.1-pro", "Quenepa-Image-2.1-turbo",
		"Zimage1.0_pro_prompt", "Berry0.2_pro_prompt",
	}
	assert.ElementsMatch(t, taskModels, plugin.Meta.Models)

	chatModels := []string{"Papaya1.0", "Quenepa_plus_character", "Quenepa3.8_max", "Quenepa3.8_flash", "deepseek_v4_flash_0731", "deepseek_v4.1_flash"}
	for _, m := range chatModels {
		assert.NotContains(t, plugin.Meta.Models, m)
		assert.True(t, plugin.Meta.RelaysModel(m), "chat model %s must be served via meta.relay", m)
	}
	for _, m := range taskModels {
		assert.False(t, plugin.Meta.RelaysModel(m), "task model %s must not be marked as relayed", m)
	}

	const berry07 = `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.1) : tier("1080p", u("seconds") * 0.15)`
	taskExpressions := map[string]string{
		"Berry0.7_i2v":              berry07,
		"Berry0.7":                  berry07,
		"Berry0.7_videoedit":        berry07,
		"Berry0.5_i2v_preview":      `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.05) : ` + berry07,
		"Berry0.6_i2v_flash":        `u("resolution") == "720p" ? (u("audio") == true ? tier("720p-audio", u("seconds") * 0.05) : tier("720p", u("seconds") * 0.025)) : (u("audio") == true ? tier("1080p-audio", u("seconds") * 0.075) : tier("1080p", u("seconds") * 0.0375))`,
		"Berry1.0":                  `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.05) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.1) : tier("1080p", u("seconds") * 0.2)`,
		"Berry1.0_SD":               `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.06) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.07) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.075) : tier("4k", u("seconds") * 0.1)`,
		"Berry1.0_HD":               `u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.12) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.13) : tier("4k", u("seconds") * 0.15)`,
		"Berry1.0_FHD":              `u("resolution") == "2k" ? tier("2k", u("seconds") * 0.23) : tier("4k", u("seconds") * 0.25)`,
		"Berry1.0_Turbo":            `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.068) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.14) : tier("1080p", u("seconds") * 0.28)`,
		"Berry1.0_SD_Turbo":         `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.075) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.085) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.1) : tier("4k", u("seconds") * 0.12)`,
		"Berry1.0_HD_Turbo":         `u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.14) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.15) : tier("4k", u("seconds") * 0.17)`,
		"Berry1.0_FHD_Turbo":        `u("resolution") == "2k" ? tier("2k", u("seconds") * 0.28) : tier("4k", u("seconds") * 0.3)`,
		"Strawberry1.0":             `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.053) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.106) : tier("1080p", u("seconds") * 0.212)`,
		"Strawberry1.0_SD":          `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.06) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.07) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.075) : tier("4k", u("seconds") * 0.1)`,
		"Strawberry1.0_HD":          `u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.12) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.13) : tier("4k", u("seconds") * 0.15)`,
		"Strawberry1.0_FHD":         `u("resolution") == "2k" ? tier("2k", u("seconds") * 0.23) : tier("4k", u("seconds") * 0.25)`,
		"Strawberry1.0_Turbo":       `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.072 + u("input_seconds") * 0.043) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.148 + u("input_seconds") * 0.089) : tier("1080p", u("seconds") * 0.296 + u("input_seconds") * 0.178)`,
		"Strawberry1.0_SD_Turbo":    `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.075 + u("input_seconds") * 0.043) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.085 + u("input_seconds") * 0.043) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.1 + u("input_seconds") * 0.043) : tier("4k", u("seconds") * 0.12 + u("input_seconds") * 0.043)`,
		"Strawberry1.0_HD_Turbo":    `u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.14 + u("input_seconds") * 0.089) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.15 + u("input_seconds") * 0.089) : tier("4k", u("seconds") * 0.17 + u("input_seconds") * 0.089)`,
		"Strawberry1.0_FHD_Turbo":   `u("resolution") == "2k" ? tier("2k", u("seconds") * 0.28 + u("input_seconds") * 0.178) : tier("4k", u("seconds") * 0.3 + u("input_seconds") * 0.178)`,
		"Berry0.2_i2v_pro":          `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.02) : tier("720p", u("seconds") * 0.04)`,
		"Berry0.2_i2v_lora":         `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.02) : tier("720p", u("seconds") * 0.04)`,
		"Berry0.7_i2v_pro":          `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.13) : tier("1080p", u("seconds") * 0.2)`,
		"Blueberry1.1":              `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.07) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.14) : tier("1080p", u("seconds") * 0.18)`,
		"W_animate":                 `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.053) : tier("720p", u("seconds") * 0.11)`,
		"flashvsr":                  `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.016) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.024) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.032) : tier("4k", u("seconds") * 0.053)`,
		"Zimage2.0_pro":             `tier("base", u("image_count") * 0.02)`,
		"Zimage1.0_pro":             `tier("base", u("image_count") * 0.013)`,
		"Quenepa_image_edit_pro":    `u("input_images") == "1" ? tier("1", u("image_count") * 0.04) : u("input_images") == "2" ? tier("2", u("image_count") * 0.043) : tier("3", u("image_count") * 0.046)`,
		"Quenepa_image_edit2.1_pro": `u("input_images") == "1" ? tier("1", u("image_count") * 0.05) : u("input_images") == "2" ? tier("2", u("image_count") * 0.053) : tier("3", u("image_count") * 0.056)`,
		"Faces_swap":                `tier("base", u("image_count") * 0.013)`,
		"Head_swap":                 `tier("base", u("image_count") * 0.013)`,
		"Quenepa_image_3.0":         `tier("base", u("image_count") * 0.03 + u("input_images") * 0.003)`,
		"Quenepa_image_3.0_pro":     `u("resolution") == "1k" ? tier("1k", u("image_count") * 0.04 + u("input_images") * 0.003) : tier("2k", u("image_count") * 0.075 + u("input_images") * 0.003)`,
		"Quenepa-Image-2.1-pro":     `tier("base", u("image_count") * 0.04)`,
		"Quenepa-Image-2.1-turbo":   `tier("base", u("image_count") * 0.016)`,
		"Zimage1.0_pro_prompt":      `tier("base", u("calls") * 0.001)`,
		"Berry0.2_pro_prompt":       `tier("base", u("calls") * 0.001)`,
	}
	chatExpressions := map[string]string{
		"Papaya1.0":              `tier("base", p * 0.15 + c * 0.45)`,
		"Quenepa_plus_character": `tier("base", p * 0.115 + c * 0.287 + cr * 0.023)`,
		"Quenepa3.8_max":         `tier("base", p * 2 + c * 6 + cr * 0.25 + cc * 2.5)`,
		"deepseek_v4_flash_0731": `hour("Asia/Shanghai") >= 8 && hour("Asia/Shanghai") < 22 ? tier("peak", p * 0.44 + cr * 0.044 + c * 1.32) : tier("off_peak", p * 0.22 + cr * 0.022 + c * 0.66)`,
	}

	generation := jsplugin.DefaultRegistry.Generation()
	for _, m := range taskModels {
		assert.Equal(t, []*jsplugin.LoadedPlugin{plugin}, generation.PluginsByModel(m), m)
		schema, _ := plugin.Meta.UsageForModel(m)
		assert.NotEmpty(t, slices.Collect(maps.Keys(schema)), m)
		assert.NoError(t, billing_setting.SmokeTestTaskExpr(taskExpressions[m], schema), m)
	}
	for m, expr := range chatExpressions {
		assert.NoError(t, billing_setting.SmokeTestExpr(expr), m)
	}
}

func TestMioRouterPluginServesChatAndAsyncTasksEndToEnd(t *testing.T) {
	const (
		mioKey = "sk-miorouter-test"
		all30  = "Berry1.0,Berry1.0_SD,Berry1.0_HD,Berry1.0_FHD,Berry1.0_Turbo,Berry1.0_SD_Turbo,Berry1.0_HD_Turbo,Berry1.0_FHD_Turbo," +
			"Berry0.2_i2v_pro,Berry0.2_i2v_lora,Berry0.7_i2v_pro,Blueberry1.1,W_animate,flashvsr," +
			"Zimage2.0_pro,Zimage1.0_pro,Quenepa_image_edit_pro,Quenepa_image_edit2.1_pro,Faces_swap,Head_swap," +
			"Quenepa_image_3.0,Quenepa_image_3.0_pro,Quenepa-Image-2.1-pro,Quenepa-Image-2.1-turbo," +
			"Papaya1.0,Quenepa_plus_character,Quenepa3.8_max,deepseek_v4_flash_0731,Zimage1.0_pro_prompt,Berry0.2_pro_prompt"
	)

	fetchSetting := system_setting.GetFetchSetting()
	previousFetch := *fetchSetting
	fetchSetting.AllowPrivateIp = true
	fetchSetting.AllowedPorts = []string{"1-65535"}
	t.Cleanup(func() {
		*fetchSetting = previousFetch
		service.InitHttpClient()
	})

	harness := newRelayHarness(t)
	engine := gin.New()
	SetRelayRouter(engine)
	SetVideoRouter(engine)
	SetTaskRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	require.NoError(t, jsplugin.DefaultRegistry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, productionPluginRouteHandlers).prepare))
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.SetGenerationPreparer(nil)) })
	require.Empty(t, jsplugin.DefaultRegistry.RoutingErrors())
	require.Empty(t, jsplugin.DefaultRegistry.Generation().SkippedRoutes())
	engine.NoRoute((&pluginRouteDispatcher{registry: jsplugin.DefaultRegistry}).dispatch)

	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		harness.active.Add(1)
		defer harness.active.Add(-1)
		engine.ServeHTTP(w, r)
	}))
	t.Cleanup(gateway.Close)

	previousAdaptor := service.GetTaskAdaptorFunc
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(platform) }
	t.Cleanup(func() { service.GetTaskAdaptorFunc = previousAdaptor })

	expressions := map[string]string{
		"Papaya1.0":                 `tier("base", p * 0.15 + c * 0.45)`,
		"Quenepa_plus_character":    `tier("base", p * 0.115 + c * 0.287 + cr * 0.023)`,
		"Quenepa3.8_max":            `tier("base", p * 2 + c * 6 + cr * 0.25 + cc * 2.5)`,
		"deepseek_v4_flash_0731":    `hour("Asia/Shanghai") >= 8 && hour("Asia/Shanghai") < 22 ? tier("peak", p * 0.44 + cr * 0.044 + c * 1.32) : tier("off_peak", p * 0.22 + cr * 0.022 + c * 0.66)`,
		"Berry1.0":                  `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.05) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.1) : tier("1080p", u("seconds") * 0.2)`,
		"Berry1.0_SD_Turbo":         `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.075) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.085) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.1) : tier("4k", u("seconds") * 0.12)`,
		"Berry0.7_i2v_pro":          `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.13) : tier("1080p", u("seconds") * 0.2)`,
		"Berry0.2_i2v_lora":         `tier("base", u("seconds") * 0.02)`,
		"Blueberry1.1":              `tier("base", u("seconds") * 0.14)`,
		"flashvsr":                  `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.016) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.024) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.032) : tier("4k", u("seconds") * 0.053)`,
		"Zimage2.0_pro":             `tier("base", u("image_count") * 0.02)`,
		"Quenepa_image_edit2.1_pro": `u("input_images") == "1" ? tier("1", u("image_count") * 0.05) : u("input_images") == "2" ? tier("2", u("image_count") * 0.053) : tier("3", u("image_count") * 0.056)`,
		"Quenepa_image_3.0_pro":     `u("resolution") == "1k" ? tier("1k", u("image_count") * 0.04 + u("input_images") * 0.003) : tier("2k", u("image_count") * 0.075 + u("input_images") * 0.003)`,
		"Zimage1.0_pro_prompt":      `tier("base", u("calls") * 0.001)`,
		"Strawberry1.0_SD_Turbo":    `u("resolution") == "720p" ? tier("720p", u("seconds") * 0.075 + u("input_seconds") * 0.043) : u("resolution") == "1080p" ? tier("1080p", u("seconds") * 0.085 + u("input_seconds") * 0.043) : u("resolution") == "2k" ? tier("2k", u("seconds") * 0.1 + u("input_seconds") * 0.043) : tier("4k", u("seconds") * 0.12 + u("input_seconds") * 0.043)`,
		"wan3.0-video":              `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.1) : u("resolution") == "720p" ? tier("720p", u("seconds") * 0.15) : tier("1080p", u("seconds") * 0.2)`,
	}
	modes := make(map[string]string, len(expressions))
	for m := range expressions {
		modes[m] = "tiered_expr"
	}
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(option, value string) error {
		if option == "billing_setting.billing_mode" || option == "billing_setting.billing_expr" {
			saved[option] = value
		}
		return nil
	}))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	modeJSON, err := common.Marshal(modes)
	require.NoError(t, err)
	exprJSON, err := common.Marshal(expressions)
	require.NoError(t, err)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": string(modeJSON),
		"billing_setting.billing_expr": string(exprJSON),
	}))

	installMioChannel := func(t *testing.T) *model.Channel {
		ch := harness.pluginChannel("miorouter", mioKey)
		ch.Models = all30 + ",Strawberry1.0_SD_Turbo"
		return harness.install(t, ch)
	}

	callJSON := func(t *testing.T, method, path, body string) (int, string) {
		req, err := http.NewRequest(method, gateway.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+relayTestToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		harness.waitIdle(t)
		return resp.StatusCode, string(raw)
	}
	spent := func(t *testing.T) int {
		var user model.User
		require.NoError(t, model.DB.First(&user, harness.userID).Error)
		return 100_000_000 - user.Quota
	}
	quota := func(dollars float64) int { return int(dollars*common.QuotaPerUnit + 0.5) }
	lastTask := func(t *testing.T) model.Task {
		var task model.Task
		require.NoError(t, model.DB.Order("id DESC").First(&task).Error)
		return task
	}
	pollNext := func(t *testing.T, channel *model.Channel) model.Task {
		task := lastTask(t)
		upID := task.GetUpstreamTaskID()
		service.DispatchPlatformUpdate(context.Background(), task.Platform, map[int][]string{channel.Id: {upID}}, map[string]*model.Task{upID: &task})
		return lastTask(t)
	}

	t.Run("regional restrictions cover native, generic and legacy submissions", func(t *testing.T) {
		channel := installMioChannel(t)
		task := model.Task{TaskID: "geo-video", ChannelId: channel.Id, UserId: harness.userID, Status: model.TaskStatusSuccess, Properties: model.Properties{OriginModelName: "Berry1.0"}}
		require.NoError(t, model.DB.Create(&task).Error)
		settings := system_setting.GetGeoBlockSettings()
		saved := *settings
		defer func() { *settings = saved }()
		settings.Enabled = true
		settings.BlockAllModels = false
		settings.Families = []system_setting.GeoBlockFamily{{Key: "berry", Prefixes: []string{"berry", "mtree/berry"}, BlockedCountries: []string{"CN"}}}
		for path, body := range map[string]string{
			"/miorouter/vendors/mtree/Berry1.0_SD_Turbo/v1/generation": `{"input":{"payload":{"prompt":"sunset","duration":5}}}`,
			"/v1/videos/geo-video/remix":                               `{"prompt":"sunset"}`,
			"/v1/tasks/miorouter":                                      `{"model":"Berry1.0","prompt":"sunset","seconds":"5"}`,
			"/v1/video/generations":                                    `{"model":"Berry1.0","prompt":"sunset","seconds":"5"}`,
		} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+relayTestToken)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("CloudFront-Viewer-Country", "CN")
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s", path, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "region_not_supported")
		}
		assert.Zero(t, spent(t))
	})
	t.Run("chat models relay with mtree prefix and protocol-specific paths", func(t *testing.T) {
		installMioChannel(t)
		harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
			if strings.Contains(req.Body, `"stream":true`) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"OK\"}}]}\n\n")
				_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"total_tokens\":12}}\n\n")
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.HasSuffix(req.URL, "/v1/messages"):
				_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"mtree/Papaya1.0","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`)
			case strings.HasSuffix(req.URL, "/v1/responses"):
				_, _ = io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"mtree/Papaya1.0","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`)
			default:
				writeChat(w, req)
			}
		}

		for name, tc := range map[string]struct {
			path, body, wantURL, wantModel, wantAnthropicVer string
		}{
			"papaya chat completions": {
				path:      "/v1/chat/completions",
				body:      `{"model":"Papaya1.0","messages":[{"role":"user","content":"hi"}],"max_tokens":16}`,
				wantURL:   "/vendors/mtree/Papaya1.0/v1/chat/completions",
				wantModel: "mtree/Papaya1.0",
			},
			"papaya responses": {
				path:      "/v1/responses",
				body:      `{"model":"Papaya1.0","input":"hi"}`,
				wantURL:   "/vendors/mtree/Papaya1.0/v1/responses",
				wantModel: "mtree/Papaya1.0",
			},
			"papaya messages": {
				path:             "/v1/messages",
				body:             `{"model":"Papaya1.0","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`,
				wantURL:          "/vendors/mtree/Papaya1.0/v1/messages",
				wantModel:        "mtree/Papaya1.0",
				wantAnthropicVer: "2023-06-01",
			},
			"papaya gemini generateContent": {
				path:      "/v1beta/models/Papaya1.0:generateContent",
				body:      `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
				wantURL:   "/vendors/mtree/Papaya1.0/v1/chat/completions",
				wantModel: "mtree/Papaya1.0",
			},
			"papaya streaming SSE": {
				path:      "/v1/chat/completions",
				body:      `{"model":"Papaya1.0","stream":true,"messages":[{"role":"user","content":"hi"}],"max_tokens":16}`,
				wantURL:   "/vendors/mtree/Papaya1.0/v1/chat/completions",
				wantModel: "mtree/Papaya1.0",
			},
			"character converts responses to chat completions": {
				path:      "/v1/responses",
				body:      `{"model":"Quenepa_plus_character","input":"hello"}`,
				wantURL:   "/vendors/mtree/Quenepa_plus_character/v1/chat/completions",
				wantModel: "mtree/Quenepa_plus_character",
			},
			"quenepa 3.8 max chat": {
				path:      "/v1/chat/completions",
				body:      `{"model":"Quenepa3.8_max","messages":[{"role":"user","content":"hi"}]}`,
				wantURL:   "/vendors/mtree/Quenepa3.8_max/v1/chat/completions",
				wantModel: "mtree/Quenepa3.8_max",
			},
			"deepseek v4 flash 0731 chat": {
				path:      "/v1/chat/completions",
				body:      `{"model":"deepseek_v4_flash_0731","messages":[{"role":"user","content":"hi"}]}`,
				wantURL:   "/vendors/mtree/deepseek_v4_flash_0731/v1/chat/completions",
				wantModel: "mtree/deepseek_v4_flash_0731",
			},
		} {
			t.Run(name, func(t *testing.T) {
				harness.upstream.reset()
				status, body := callJSON(t, http.MethodPost, tc.path, tc.body)
				require.Equal(t, http.StatusOK, status, body)
				reqs := harness.upstream.captured()
				require.Len(t, reqs, 1)
				assert.Equal(t, tc.wantURL, reqs[0].URL)
				assert.Equal(t, "Bearer "+mioKey, reqs[0].Header.Get("Authorization"))
				assert.Equal(t, tc.wantModel, gjson.Get(reqs[0].Body, "model").String())
				if tc.wantAnthropicVer != "" {
					assert.Equal(t, tc.wantAnthropicVer, reqs[0].Header.Get("anthropic-version"))
				}
			})
		}
	})

	t.Run("native /miorouter/vendors/mtree/:model/v1/generation submit/poll/settle/refund", func(t *testing.T) {
		ch := installMioChannel(t)
		for _, tc := range []struct {
			name        string
			path        string
			body        string
			wantUpPath  string
			wantUpModel string
			created     string
			running     string
			done        string
			failed      string
			reserved    float64
			settled     float64
			checkSubmit func(t *testing.T, submitBody string)
			checkDone   func(t *testing.T, statusBody string)
		}{
			{
				name:        "Berry1.0_SD_Turbo settles on usage.duration without adding input duration",
				path:        "/miorouter/vendors/mtree/Berry1.0_SD_Turbo/v1/generation",
				body:        `{"input":{"payload":{"prompt":"coastal sunset","resolution":"1080P","duration":5,"disable_content_moderation":false}}}`,
				wantUpPath:  "/vendors/mtree/Berry1.0_SD_Turbo/v1/generation",
				wantUpModel: "mtree/Berry1.0_SD_Turbo",
				created:     `{"code":"200","message":"Success","output":{"task_id":"mio-berry-1","task_status":"PENDING"},"request_id":"req-1"}`,
				running:     `{"code":"200","message":"Success","output":{"task_id":"mio-berry-1","task_status":"RUNNING"},"request_id":"req-1"}`,
				done:        `{"code":"200","message":"Success","output":{"task_id":"mio-berry-1","task_status":"SUCCEEDED","video_url":["` + harness.upstream.URL + `/media/berry.mp4"]},"usage":{"duration":5,"input_video_duration":0,"output_video_duration":5,"resolution":"1080p"}}`,
				failed:      `{"code":"500","message":"Generation failed","output":{"task_id":"mio-berry-1","task_status":"FAILED"},"request_id":"req-fail"}`,
				reserved:    5 * 0.085,
				settled:     5 * 0.085,
				checkDone: func(t *testing.T, statusBody string) {
					assert.Equal(t, "SUCCEEDED", gjson.Get(statusBody, "output.task_status").String())
					assert.NotEmpty(t, gjson.Get(statusBody, "output.video_url.0").String())
				},
			},
			{
				name:        "Flashvsr maps to canonical flashvsr and settles from 120s max reserve to 8s",
				path:        "/miorouter/vendors/mtree/Flashvsr/v1/generation",
				body:        `{"video":"https://cdn.example/in.mp4","target_resolution":"4k"}`,
				wantUpPath:  "/vendors/mtree/Flashvsr/v1/generation",
				wantUpModel: "mtree/Flashvsr",
				created:     `{"code":"200","message":"Success","output":{"task_id":"mio-vsr-1","task_status":"PENDING"}}`,
				running:     `{"code":"200","message":"Success","output":{"task_id":"mio-vsr-1","task_status":"RUNNING"}}`,
				done:        `{"code":"200","message":"Success","output":{"task_id":"mio-vsr-1","task_status":"SUCCEEDED","video_url":["` + harness.upstream.URL + `/media/vsr.mp4"]},"usage":{"duration":8,"input_video_duration":8,"output_video_duration":8,"resolution":"4k"}}`,
				failed:      `{"code":"3005","message":"execution error","output":{"task_id":"mio-vsr-1","task_status":"FAILED"}}`,
				reserved:    120 * 0.053,
				settled:     8 * 0.053,
				checkDone: func(t *testing.T, statusBody string) {
					assert.Equal(t, "SUCCEEDED", gjson.Get(statusBody, "output.task_status").String())
					assert.NotEmpty(t, gjson.Get(statusBody, "output.video_url.0").String())
				},
			},
			{
				name:        "Berry0.7_i2v_pro 720p pricing",
				path:        "/miorouter/vendors/mtree/Berry0.7_i2v_pro/v1/generation",
				body:        `{"prompt":"rain","image":"https://cdn.example/a.png","resolution":"720p","duration":4}`,
				wantUpPath:  "/vendors/mtree/Berry0.7_i2v_pro/v1/generation",
				wantUpModel: "mtree/Berry0.7_i2v_pro",
				created:     `{"code":"200","message":"Success","output":{"task_id":"mio-b07p-1","task_status":"PENDING"}}`,
				running:     `{"code":"200","message":"Success","output":{"task_id":"mio-b07p-1","task_status":"RUNNING"}}`,
				done:        `{"code":"200","message":"Success","output":{"task_id":"mio-b07p-1","task_status":"SUCCEEDED","video_url":["` + harness.upstream.URL + `/media/b07p.mp4"]},"usage":{"duration":4,"resolution":"720p"}}`,
				failed:      `{"code":"3005","message":"failed","output":{"task_id":"mio-b07p-1","task_status":"FAILED"}}`,
				reserved:    4 * 0.13,
				settled:     4 * 0.13,
			},
			{
				name:        "Quenepa_image_3.0_pro charges input images plus 2K output",
				path:        "/miorouter/vendors/mtree/Quenepa_image_3.0_pro/v1/generation",
				body:        `{"prompt":"portrait","image":"https://cdn.example/a.png","reference_images":["https://cdn.example/b.png"],"resolution":"2K"}`,
				wantUpPath:  "/vendors/mtree/Quenepa_image_3.0_pro/v1/generation",
				wantUpModel: "mtree/Quenepa_image_3.0_pro",
				created:     `{"code":"200","message":"Success","output":{"task_id":"mio-q3p-1","task_status":"PENDING"}}`,
				running:     `{"code":"200","message":"Success","output":{"task_id":"mio-q3p-1","task_status":"RUNNING"}}`,
				done:        `{"code":"200","message":"Success","output":{"task_id":"mio-q3p-1","task_status":"SUCCEEDED","image_url":["` + harness.upstream.URL + `/media/q3p.png"]}}`,
				failed:      `{"code":"451","message":"safety block","output":{"task_id":"mio-q3p-1","task_status":"FAILED"}}`,
				reserved:    0.075 + 2*0.003,
				settled:     0.075 + 2*0.003,
				checkSubmit: func(t *testing.T, submitBody string) {
					assert.False(t, gjson.Get(submitBody, "input.payload.resolution").Exists())
				},
				checkDone: func(t *testing.T, statusBody string) {
					assert.Equal(t, "SUCCEEDED", gjson.Get(statusBody, "output.task_status").String())
					assert.NotEmpty(t, gjson.Get(statusBody, "output.image_url.0").String())
				},
			},
			{
				name:        "Quenepa_image_edit2.1_pro 2 input images band",
				path:        "/miorouter/vendors/mtree/Quenepa_image_edit2.1_pro/v1/generation",
				body:        `{"image":"https://cdn.example/a.png","reference_images":["https://cdn.example/b.png"],"prompt":"blend"}`,
				wantUpPath:  "/vendors/mtree/Quenepa_image_edit2.1_pro/v1/generation",
				wantUpModel: "mtree/Quenepa_image_edit2.1_pro",
				created:     `{"code":"200","message":"Success","output":{"task_id":"mio-qe21-1","task_status":"PENDING"}}`,
				running:     `{"code":"200","message":"Success","output":{"task_id":"mio-qe21-1","task_status":"RUNNING"}}`,
				done:        `{"code":"200","message":"Success","output":{"task_id":"mio-qe21-1","task_status":"SUCCEEDED","image_url":["` + harness.upstream.URL + `/media/qe21.png"]}}`,
				failed:      `{"code":"3005","message":"edit fail","output":{"task_id":"mio-qe21-1","task_status":"FAILED"}}`,
				reserved:    0.053,
				settled:     0.053,
			},
			{
				name:        "Zimage1.0_pro_prompt inline text result",
				path:        "/miorouter/vendors/mtree/Zimage1.0_pro_prompt/v1/generation",
				body:        `{"prompt":"cat","image":"https://cdn.example/cat.png"}`,
				wantUpPath:  "/vendors/mtree/Zimage1.0_pro_prompt/v1/generation",
				wantUpModel: "mtree/Zimage1.0_pro_prompt",
				created:     `{"code":"200","message":"Success","output":{"task_id":"mio-pr-1","task_status":"PENDING"}}`,
				running:     `{"code":"200","message":"Success","output":{"task_id":"mio-pr-1","task_status":"RUNNING"}}`,
				done:        `{"code":"200","message":"Success","output":{"task_id":"mio-pr-1","task_status":"SUCCEEDED","text":"A cinematic portrait of a calico cat"}}`,
				failed:      `{"code":"3005","message":"prompt fail","output":{"task_id":"mio-pr-1","task_status":"FAILED"}}`,
				reserved:    0.001,
				settled:     0.001,
				checkSubmit: func(t *testing.T, submitBody string) {
					assert.Equal(t, "cat", gjson.Get(submitBody, "input.payload.text").String())
					assert.Equal(t, "https://cdn.example/cat.png", gjson.Get(submitBody, "input.payload.image").String())
					assert.False(t, gjson.Get(submitBody, "input.payload.prompt").Exists())
				},
				checkDone: func(t *testing.T, statusBody string) {
					assert.Equal(t, "A cinematic portrait of a calico cat", gjson.Get(statusBody, "output.text").String())
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var reply atomic.Pointer[string]
				harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
					w.Header().Set("Content-Type", "application/json")
					if req.Method == http.MethodPost {
						_, _ = io.WriteString(w, tc.created)
						return
					}
					_, _ = io.WriteString(w, *reply.Load())
				}
				harness.upstream.reset()
				before := spent(t)

				status, body := callJSON(t, http.MethodPost, tc.path, tc.body)
				require.Equal(t, http.StatusOK, status, body)
				reqs := harness.upstream.captured()
				require.Len(t, reqs, 1)
				if tc.checkSubmit != nil {
					tc.checkSubmit(t, reqs[0].Body)
				}
				assert.Equal(t, tc.wantUpPath, reqs[0].URL)
				assert.Equal(t, "Bearer "+mioKey, reqs[0].Header.Get("Authorization"))
				assert.Equal(t, tc.wantUpModel, gjson.Get(reqs[0].Body, "model").String())
				assert.True(t, gjson.Get(reqs[0].Body, "input.payload").Exists())

				task := lastTask(t)
				assert.Equal(t, task.TaskID, gjson.Get(body, "output.task_id").String())
				assert.NotContains(t, body, task.GetUpstreamTaskID())
				assert.Equal(t, quota(tc.reserved), spent(t)-before)

				reply.Store(&tc.running)
				task = pollNext(t, ch)
				assert.Equal(t, model.TaskStatus(model.TaskStatusInProgress), task.Status)

				reply.Store(&tc.done)
				task = pollNext(t, ch)
				assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
				assert.Equal(t, quota(tc.settled), spent(t)-before)

				status, statusBody := callJSON(t, http.MethodGet, tc.path+"/"+task.TaskID, "")
				require.Equal(t, http.StatusOK, status, statusBody)
				assert.Equal(t, task.TaskID, gjson.Get(statusBody, "output.task_id").String())
				if tc.checkDone != nil {
					tc.checkDone(t, statusBody)
				}

				beforeFail := spent(t)
				status, _ = callJSON(t, http.MethodPost, tc.path, tc.body)
				require.Equal(t, http.StatusOK, status)
				reply.Store(&tc.failed)
				task = pollNext(t, ch)
				assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), task.Status)
				assert.Zero(t, spent(t)-beforeFail)
			})
		}
	})

	t.Run("openai_video, openai_image, openai_responses and new_api cascade", func(t *testing.T) {
		ch := installMioChannel(t)
		const fakeMP4 = "MIO_MP4"
		var mode atomic.Pointer[string]
		m := "video"
		mode.Store(&m)
		harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
			if req.URL == "/media/mio.mp4" {
				w.Header().Set("Content-Type", "video/mp4")
				_, _ = io.WriteString(w, fakeMP4)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-proto-1","task_status":"PENDING"}}`)
				return
			}
			switch *mode.Load() {
			case "prompt":
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-proto-1","task_status":"SUCCEEDED","text":"Refined sunset lake prompt"}}`)
			case "image":
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-proto-1","task_status":"SUCCEEDED","image_url":["https://cdn.example/z2pro.png"]}}`)
			default:
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-proto-1","task_status":"SUCCEEDED","video_url":["`+harness.upstream.URL+`/media/mio.mp4"]},"usage":{"duration":6,"output_video_duration":6,"resolution":"1080p"}}`)
			}
		}

		// Berry1.0 duration -1 reserves 30s at 1080p ($6.00), settles at 6s ($1.20), serves /content.
		before := spent(t)
		status, body := callJSON(t, http.MethodPost, "/v1/videos", `{"model":"Berry1.0","prompt":"ocean","seconds":-1,"resolution":"1080p"}`)
		require.Equal(t, http.StatusOK, status, body)
		assert.Equal(t, quota(30*0.2), spent(t)-before)

		task := pollNext(t, ch)
		assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
		assert.Equal(t, quota(6*0.2), spent(t)-before)

		contentReq, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/videos/"+task.TaskID+"/content", nil)
		require.NoError(t, err)
		contentReq.Header.Set("Authorization", "Bearer "+relayTestToken)
		contentResp, err := http.DefaultClient.Do(contentReq)
		require.NoError(t, err)
		rawBytes, err := io.ReadAll(contentResp.Body)
		contentResp.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, contentResp.StatusCode)
		assert.Equal(t, fakeMP4, string(rawBytes))

		// Zimage2.0_pro via /v1/images/generations.
		imgMode := "image"
		mode.Store(&imgMode)
		go func() {
			for range 100 {
				var task model.Task
				if err := model.DB.Where("status = ? AND channel_id = ?", model.TaskStatusSubmitted, ch.Id).Order("id DESC").First(&task).Error; err == nil {
					upID := task.GetUpstreamTaskID()
					service.DispatchPlatformUpdate(context.Background(), task.Platform, map[int][]string{ch.Id: {upID}}, map[string]*model.Task{upID: &task})
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
		}()
		beforeImg := spent(t)
		status, imgBody := callJSON(t, http.MethodPost, "/v1/images/generations", `{"model":"Zimage2.0_pro","prompt":"vase","size":"1024x1024"}`)
		require.Equal(t, http.StatusOK, status, imgBody)
		assert.Equal(t, quota(0.02), spent(t)-beforeImg)
		assert.Contains(t, gjson.Get(imgBody, "data.0.url").String(), "z2pro.png")

		// Prompt optimization via /v1/responses background mode returns inline text.
		prMode := "prompt"
		mode.Store(&prMode)
		beforePr := spent(t)
		status, respCreate := callJSON(t, http.MethodPost, "/v1/responses", `{"model":"Zimage1.0_pro_prompt","input":"sunset lake","background":true}`)
		require.Equal(t, http.StatusOK, status, respCreate)
		assert.Equal(t, quota(0.001), spent(t)-beforePr)
		respID := gjson.Get(respCreate, "id").String()
		pollNext(t, ch)
		status, respGet := callJSON(t, http.MethodGet, "/v1/responses/"+respID, "")
		require.Equal(t, http.StatusOK, status, respGet)
		assert.Equal(t, "Refined sunset lake prompt", gjson.Get(respGet, "output.0.content.0.text").String())

		// New API cascade adds /miorouter prefix.
		casc := harness.newChannel(constant.ChannelTypeNewAPI, "sk-mio-cascade")
		casc.Models = "Berry1.0_SD_Turbo"
		casc.SetSetting(dto.ChannelSettings{TaskExtendPluginKeys: []string{"miorouter"}})
		harness.install(t, casc)
		harness.upstream.reset()
		status, body = callJSON(t, http.MethodPost, "/v1/videos", `{"model":"Berry1.0_SD_Turbo","prompt":"city","resolution":"720p","seconds":4}`)
		require.Equal(t, http.StatusOK, status, body)
		reqs := harness.upstream.captured()
		require.Len(t, reqs, 1)
		assert.Equal(t, "/miorouter/vendors/mtree/Berry1.0_SD_Turbo/v1/generation", reqs[0].URL)
	})

	t.Run("Strawberry1.0_SD_Turbo separate input/output seconds settlement", func(t *testing.T) {
		ch := installMioChannel(t)
		var pollBody atomic.Pointer[string]
		harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-straw-1","task_status":"PENDING"}}`)
				return
			}
			_, _ = io.WriteString(w, *pollBody.Load())
		}

		// Case 1: upstream reports both input_video_duration (3s) and output_video_duration (5s).
		// Reserves 5*0.085 + 15*0.043 = $1.07; settles 5*0.085 + 3*0.043 = $0.554.
		withIn := `{"code":"200","message":"Success","output":{"task_id":"mio-straw-1","task_status":"SUCCEEDED","video_url":["https://cdn.example/straw.mp4"]},"usage":{"input_video_duration":3,"output_video_duration":5,"resolution":"1080p"}}`
		pollBody.Store(&withIn)
		before := spent(t)
		status, body := callJSON(t, http.MethodPost, "/miorouter/vendors/mtree/Strawberry1.0_SD_Turbo/v1/generation", `{"prompt":"ocean","resolution":"1080p","duration":5,"reference_videos":["https://cdn.example/ref.mp4"]}`)
		require.Equal(t, http.StatusOK, status, body)
		assert.Equal(t, quota(5*0.085+15*0.043), spent(t)-before)
		task := pollNext(t, ch)
		assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
		assert.Equal(t, quota(5*0.085+3*0.043), spent(t)-before)

		// Case 2: upstream omits input_video_duration (only returns duration: 5).
		// Must keep reserved 15s input_seconds ($1.07) rather than refunding input fee to 0.
		withoutIn := `{"code":"200","message":"Success","output":{"task_id":"mio-straw-1","task_status":"SUCCEEDED","video_url":["https://cdn.example/straw2.mp4"]},"usage":{"duration":5,"resolution":"1080p"}}`
		pollBody.Store(&withoutIn)
		before2 := spent(t)
		status, body = callJSON(t, http.MethodPost, "/miorouter/vendors/mtree/Strawberry1.0_SD_Turbo/v1/generation", `{"prompt":"ocean","resolution":"1080p","duration":5,"reference_videos":["https://cdn.example/ref.mp4"]}`)
		require.Equal(t, http.StatusOK, status, body)
		assert.Equal(t, quota(5*0.085+15*0.043), spent(t)-before2)
		task = pollNext(t, ch)
		assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
		assert.Equal(t, quota(5*0.085+15*0.043), spent(t)-before2)
	})

	t.Run("Zimage2.0_pro parses alternate upstream image output shapes", func(t *testing.T) {
		ch := installMioChannel(t)
		var pollBody atomic.Pointer[string]
		var taskSeq atomic.Int64
		harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				id := fmt.Sprintf("mio-zimg-%d", taskSeq.Add(1))
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"`+id+`","task_status":"PENDING"}}`)
				return
			}
			_, _ = io.WriteString(w, *pollBody.Load())
		}

		cases := []struct {
			name    string
			payload string
			wantURL string
		}{
			{
				name:    "output.choices[].message.content[].image",
				payload: `{"code":"200","message":"Success","output":{"task_id":"mio-zimg-1","task_status":"SUCCEEDED","choices":[{"message":{"role":"assistant","content":[{"image":"https://cdn.example/z1.png"}]}}]}}`,
				wantURL: "https://cdn.example/z1.png",
			},
			{
				name:    "output.image_urls array",
				payload: `{"code":"200","message":"Success","output":{"task_id":"mio-zimg-2","task_status":"SUCCEEDED","image_urls":["https://cdn.example/z2.png"]}}`,
				wantURL: "https://cdn.example/z2.png",
			},
			{
				name:    "output.results with image_url object",
				payload: `{"code":"200","message":"Success","output":{"task_id":"mio-zimg-3","task_status":"SUCCEEDED","results":[{"image_url":"https://cdn.example/z3.png"}]}}`,
				wantURL: "https://cdn.example/z3.png",
			},
			{
				name:    "top-level data array",
				payload: `{"code":"200","message":"Success","output":{"task_id":"mio-zimg-4","task_status":"SUCCEEDED"},"data":[{"url":"https://cdn.example/z4.png"}]}`,
				wantURL: "https://cdn.example/z4.png",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				p := tc.payload
				pollBody.Store(&p)
				status, body := callJSON(t, http.MethodPost, "/miorouter/vendors/mtree/Zimage2.0_pro/v1/generation", `{"prompt":"minimalist vase"}`)
				require.Equal(t, http.StatusOK, status, body)
				task := pollNext(t, ch)
				assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
				assert.Empty(t, task.FailReason)
				qStatus, qBody := callJSON(t, http.MethodGet, "/miorouter/vendors/mtree/Zimage2.0_pro/v1/generation/"+task.TaskID, "")
				require.Equal(t, http.StatusOK, qStatus, qBody)
				assert.Contains(t, qBody, tc.wantURL)
			})
		}
	})

	t.Run("cross-plugin model_mapping routes wan3.0-video to miorouter Berry1.0", func(t *testing.T) {
		ch := harness.pluginChannel("miorouter", mioKey)
		ch.Models = "wan3.0-video,Berry1.0"
		mapping := `{"wan3.0-video":"Berry1.0"}`
		ch.ModelMapping = &mapping
		installed := harness.install(t, ch)

		harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
			w.Header().Set("Content-Type", "application/json")
			if req.Method == http.MethodPost {
				if gjson.Get(req.Body, "input.payload.first_frame").Exists() {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"code":"upstream_error","message":"Unexpected input. first_frame is not a valid input option."}`)
					return
				}
				_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-wan3-map-1","task_status":"PENDING"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":"200","message":"Success","output":{"task_id":"mio-wan3-map-1","task_status":"SUCCEEDED","video_url":["https://cdn.example/wan3-mapped.mp4"]},"usage":{"duration":5,"resolution":"1080p"}}`)
		}
		harness.upstream.reset()

		status, body := callJSON(t, http.MethodPost, "/v1/videos", `{"model":"wan3.0-video","prompt":"aerial coastal cliffs","seconds":"5","input_reference":{"image_url":"https://cdn.example/start.png"}}`)
		require.Equal(t, http.StatusOK, status, body)
		reqs := harness.upstream.captured()
		require.Len(t, reqs, 1)
		assert.Equal(t, "/vendors/mtree/Berry1.0/v1/generation", reqs[0].URL)
		assert.Equal(t, "mtree/Berry1.0", gjson.Get(reqs[0].Body, "model").String())
		payload := gjson.Get(reqs[0].Body, "input.payload")
		assert.JSONEq(t, `[{"type":"first_frame","url":"https://cdn.example/start.png"}]`, payload.Get("media").Raw)
		assert.False(t, payload.Get("first_frame").Exists())
		assert.False(t, payload.Get("input_reference").Exists())

		task := pollNext(t, installed)
		assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
		assert.Empty(t, task.FailReason)
	})

	t.Run("video media follows the selected model schema", func(t *testing.T) {
		installMioChannel(t)
		harness.upstream.respond = func(w http.ResponseWriter, _ int, req capturedRequest) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"code":"200","output":{"task_id":"mio-video-media-1","task_status":"PENDING"}}`)
		}
		for _, tc := range []struct {
			name, body, wantField, wantValue string
		}{
			{"Strawberry reference media", `{"model":"Strawberry1.0_SD_Turbo","input_reference":"https://cdn.example/start.png","reference_videos":["https://cdn.example/ref.mp4"]}`,
				"media", `[{"type":"reference_image","url":"https://cdn.example/start.png"},{"type":"reference_video","url":"https://cdn.example/ref.mp4"}]`},
			{"Blueberry first frame", `{"model":"Blueberry1.1","input_reference":"https://cdn.example/start.png"}`,
				"media", `[{"type":"first_frame","url":"https://cdn.example/start.png"}]`},
			{"Berry 0.7 first frame", `{"model":"Berry0.7_i2v_pro","prompt":"ocean","input_reference":"https://cdn.example/start.png"}`,
				"first_frame", `"https://cdn.example/start.png"`},
			{"Berry 0.2 image", `{"model":"Berry0.2_i2v_lora","prompt":"ocean","input_reference":"https://cdn.example/start.png"}`,
				"image", `"https://cdn.example/start.png"`},
			{"Berry explicit keyframes", `{"model":"Berry1.0","media":[{"type":"first_frame","url":"https://cdn.example/start.png"},{"type":"last_frame","url":"https://cdn.example/end.png"}]}`,
				"media", `[{"type":"first_frame","url":"https://cdn.example/start.png"},{"type":"last_frame","url":"https://cdn.example/end.png"}]`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				harness.upstream.reset()
				status, body := callJSON(t, http.MethodPost, "/v1/videos", tc.body)
				require.Equal(t, http.StatusOK, status, body)
				reqs := harness.upstream.captured()
				require.Len(t, reqs, 1)
				payload := gjson.Get(reqs[0].Body, "input.payload")
				assert.JSONEq(t, tc.wantValue, payload.Get(tc.wantField).Raw)
				for _, field := range []string{"first_frame", "image", "reference_videos", "input_reference"} {
					if field != tc.wantField {
						assert.False(t, payload.Get(field).Exists(), field)
					}
				}
			})
		}
		t.Run("multipart input reference", func(t *testing.T) {
			harness.upstream.reset()
			contentType, body := multipartRequest(t, map[string]string{"model": "Berry1.0", "prompt": "ocean"},
				formFile{field: "input_reference", filename: "frame.png", contentType: "image/png", content: []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}})
			req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/videos", strings.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+relayTestToken)
			req.Header.Set("Content-Type", contentType)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			harness.waitIdle(t)
			require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
			reqs := harness.upstream.captured()
			require.Len(t, reqs, 1)
			assert.JSONEq(t, `[{"type":"first_frame","url":"data:image/png;base64,iVBORw0KGgo="}]`, gjson.Get(reqs[0].Body, "input.payload.media").Raw)
		})
	})

	t.Run("invalid requests are refused before reserving quota or calling upstream", func(t *testing.T) {
		installMioChannel(t)
		for name, tc := range map[string]struct {
			path, body, errSubstr string
		}{
			"Berry typed reference with explicit frame": {
				path: "/v1/videos", body: `{"model":"Berry1.0","first_frame":"https://cdn.example/start.png","media":[{"type":"reference_image","url":"https://cdn.example/ref.png"}]}`,
				errSubstr: "cannot mix keyframe fields",
			},
			"Berry keyframes mixed with reference inputs": {
				path:      "/v1/videos",
				body:      `{"model":"Berry1.0","first_frame":"https://cdn.example/start.png","reference_images":["https://cdn.example/ref.png"]}`,
				errSubstr: "cannot mix keyframe fields",
			},
			"Blueberry without input image": {
				path:      "/v1/videos",
				body:      `{"model":"Blueberry1.1","prompt":"ocean"}`,
				errSubstr: "requires exactly one first frame",
			},
			"Quenepa_image_edit2.1_pro > 3 input images": {
				path:      "/miorouter/vendors/mtree/Quenepa_image_edit2.1_pro/v1/generation",
				body:      `{"image":"https://cdn.example/1.png","reference_images":["https://cdn.example/2.png","https://cdn.example/3.png","https://cdn.example/4.png"],"prompt":"edit"}`,
				errSubstr: "accepts at most 3 input images",
			},
			"Flashvsr missing resolution": {
				path:      "/v1/videos",
				body:      `{"model":"flashvsr","video":"https://cdn.example/in.mp4"}`,
				errSubstr: "resolution is required",
			},
			"Faces_swap missing face_image": {
				path:      "/miorouter/vendors/mtree/Faces_swap/v1/generation",
				body:      `{"image":"https://cdn.example/1.png"}`,
				errSubstr: "requires face_image",
			},
			"Zimage2.0_pro n > 128": {
				path:      "/v1/images/generations",
				body:      `{"model":"Zimage2.0_pro","prompt":"vase","n":129}`,
				errSubstr: "between 1 and 128",
			},
			"seed out of bounds": {
				path:      "/miorouter/vendors/mtree/Berry1.0/v1/generation",
				body:      `{"prompt":"cat","seed":-2}`,
				errSubstr: "seed must be an integer between -1 and",
			},
		} {
			t.Run(name, func(t *testing.T) {
				harness.upstream.reset()
				before := spent(t)
				status, body := callJSON(t, http.MethodPost, tc.path, tc.body)
				assert.Equal(t, http.StatusBadRequest, status, body)
				assert.Contains(t, body, tc.errSubstr)
				assert.Empty(t, harness.upstream.captured())
				assert.Zero(t, spent(t)-before)
			})
		}
	})
}
