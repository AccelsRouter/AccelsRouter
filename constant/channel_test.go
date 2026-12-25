package constant

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetChannelBaseURLIsBoundsSafe(t *testing.T) {
	assert.Empty(t, GetChannelBaseURL(ChannelTypeTaskPlugin))
	assert.Empty(t, GetChannelBaseURL(9999))
}

func TestArkAPIBaseURLStripsVersionSegment(t *testing.T) {
	cases := map[string]string{
		"":                                   "",
		"https://ark.cn-beijing.volces.com":  "https://ark.cn-beijing.volces.com",
		"https://ark.cn-beijing.volces.com/": "https://ark.cn-beijing.volces.com",
		"https://ark.cn-beijing.volces.com/api/v3":                  "https://ark.cn-beijing.volces.com",
		"https://ark.cn-beijing.volces.com/api/v3/":                 "https://ark.cn-beijing.volces.com",
		"https://ark.ap-southeast.bytepluses.com/api/v3":            "https://ark.ap-southeast.bytepluses.com",
		"https://ark.cn-beijing.volces.com/api/v3/chat/completions": "https://ark.cn-beijing.volces.com/api/v3/chat/completions",
	}
	for input, want := range cases {
		assert.Equal(t, want, ArkAPIBaseURL(input), input)
	}
}
