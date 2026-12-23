package controller

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseModelPricingGrid(t *testing.T) {
	grid := [][]string{
		{"模型名称", "批发折", "日限额", "月限额", "并发", "RPM", "TPM"},
		{"gpt-5.2", "0.85", "100", "2000", "10", "60", "50000"},
		{"", "0.9", "", "", "", "", ""},
		{"   ", "", "", "", "", "", ""},
		{"claude-sonnet-4-6", "1.05", "", "", "", "", ""},
	}
	rows, errs, err := parseModelPricingGrid(grid)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Len(t, errs, 1)

	assert.Equal(t, 2, rows[0].Row)
	assert.Equal(t, "gpt-5.2", rows[0].ModelName)
	assert.Equal(t, "0.85", rows[0].Ratio)
	assert.Equal(t, "100", rows[0].DailySpendUSD)
	assert.Equal(t, "2000", rows[0].MonthlySpendUSD)
	assert.Equal(t, "10", rows[0].MaxConcurrency)
	assert.Equal(t, "60", rows[0].RPM)
	assert.Equal(t, "50000", rows[0].TPM)

	assert.Equal(t, 5, rows[1].Row)
	assert.Equal(t, "claude-sonnet-4-6", rows[1].ModelName)
	assert.Equal(t, "1.05", rows[1].Ratio)

	assert.Equal(t, 3, errs[0].Row)
	assert.Equal(t, "Missing model_name", errs[0].Message)
}

func TestParseModelPricingGridMissingHeader(t *testing.T) {
	_, _, err := parseModelPricingGrid([][]string{{"ratio"}, {"0.85"}})
	require.Error(t, err)
}

func TestReadCSVGridStripsUTF8BOM(t *testing.T) {
	raw := append([]byte{0xEF, 0xBB, 0xBF}, []byte("model_name,ratio\ngpt-5.2,0.85\n")...)
	grid, err := readCSVGrid(raw)
	require.NoError(t, err)
	rows, errs, err := parseModelPricingGrid(grid)
	require.NoError(t, err)
	assert.Empty(t, errs)
	require.Len(t, rows, 1)
	assert.Equal(t, "gpt-5.2", rows[0].ModelName)
	assert.Equal(t, "0.85", rows[0].Ratio)
}

func TestBytePlusChannelCredLookup(t *testing.T) {
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	prev := common.OptionMap[customBytePlusChannelCredsOption]
	common.OptionMap[customBytePlusChannelCredsOption] = `{"42":{"access_key":"AK-TEST-42","secret_key":"SK-TEST-42"}}`
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap[customBytePlusChannelCredsOption] = prev
		common.OptionMapRWMutex.Unlock()
	})

	cred, ok := getBytePlusChannelCred(42)
	require.True(t, ok)
	assert.Equal(t, "AK-TEST-42", cred.AccessKey)
	assert.Equal(t, "SK-TEST-42", cred.SecretKey)

	_, ok = getBytePlusChannelCred(99)
	assert.False(t, ok)
}

func TestModelPricingPercentWorkbook(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"rows":[{"model_name":"chat","ratio":"0.85"},{"model_name":"other","ratio":"1.2"},{"model_name":"blank"}]}`))
	ExportModelPricingSheet(c)
	grid, err := readXLSXGrid(w.Body.Bytes())
	require.NoError(t, err)
	require.Len(t, grid, 4)
	assert.Equal(t, "rate_percent", grid[0][1])
	assert.Equal(t, "85%", grid[1][1])
	assert.Equal(t, "120%", grid[2][1])
	rows, issues, err := parseModelPricingGrid(grid)
	require.NoError(t, err)
	require.Empty(t, issues)
	require.Len(t, rows, 3)
	assert.Equal(t, "0.85", rows[0].Ratio)
	assert.Equal(t, "1.2", rows[1].Ratio)
	assert.Empty(t, rows[2].Ratio)
	for _, tc := range []struct{ header, raw, want string }{
		{"ratio", "1", "1"}, {"rate_percent", "1", "0.01"}, {"rate_percent", "200", "2"},
		{"ratio", "85%", "0.85"}, {"rate_percent", "85.00%", "0.85"}, {"rate_percent", "0.85", ""},
		{"rate_percent", "201", ""}, {"ratio", "85", ""}, {"rate_percent", "85.5", ""},
	} {
		rows, issues, err := parseModelPricingGrid([][]string{{"model_name", tc.header}, {"chat", tc.raw}})
		require.NoError(t, err)
		if tc.want == "" {
			assert.Empty(t, rows)
			assert.Len(t, issues, 1)
			continue
		}
		require.Empty(t, issues)
		require.Len(t, rows, 1)
		assert.Equal(t, tc.want, rows[0].Ratio)
	}
	_, _, err = parseModelPricingGrid([][]string{{"model_name", "ratio", "rate_percent"}})
	require.Error(t, err)
}
