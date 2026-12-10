package controller

import (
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
