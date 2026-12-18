package model

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/common/limiter"
	"github.com/QuantumNous/new-api/common/smartroute"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
// channel2advancedCustomConfig caches parsed Advanced Custom (type 58) configs so
// path-aware selection avoids re-parsing JSON per request. Refreshed on full sync.
var channel2advancedCustomConfig map[int]*kitdto.AdvancedCustomConfig
var channelSyncLock sync.RWMutex

// channelCacheReloadLock runs one channel cache reload at a time, so a reload
// that read the database earlier never publishes over a later one.
var channelCacheReloadLock sync.Mutex

func InitChannelCache() {
	channelCacheReloadLock.Lock()
	defer channelCacheReloadLock.Unlock()
	if !common.MemoryCacheEnabled {
		InvalidatePricingCache()
		rebuildTaskAliasView()
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	newChannel2advancedCustomConfig := make(map[int]*kitdto.AdvancedCustomConfig)
	var channels []*Channel
	DB.Find(&channels)
	for _, channel := range channels {
		newChannelId2channel[channel.Id] = channel
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
				newChannel2advancedCustomConfig[channel.Id] = config
			}
		}
	}
	var abilities []*Ability
	DB.Find(&abilities)
	groups := make(map[string]bool)
	for _, ability := range abilities {
		groups[ability.Group] = true
	}
	newGroup2model2channels := make(map[string]map[string][]int)
	for group := range groups {
		newGroup2model2channels[group] = make(map[string][]int)
	}
	for _, channel := range channels {
		if channel.Status != common.ChannelStatusEnabled {
			continue // skip disabled channels
		}
		groups := strings.SplitSeq(channel.Group, ",")
		for group := range groups {
			models := channel.GetModels()
			for _, model := range models {
				if _, ok := newGroup2model2channels[group][model]; !ok {
					newGroup2model2channels[group][model] = make([]int, 0)
				}
				newGroup2model2channels[group][model] = append(newGroup2model2channels[group][model], channel.Id)
			}
		}
	}

	// sort by priority
	for group, model2channels := range newGroup2model2channels {
		for model, channels := range model2channels {
			sort.Slice(channels, func(i, j int) bool {
				return newChannelId2channel[channels[i]].GetPriority() > newChannelId2channel[channels[j]].GetPriority()
			})
			newGroup2model2channels[group][model] = channels
		}
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	//channelsIDM = newChannelId2channel
	for i, channel := range newChannelId2channel {
		if channel.ChannelInfo.IsMultiKey {
			channel.Keys = channel.GetKeys()
			if channel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
				if oldChannel, ok := channelsIDM[i]; ok {
					// 存在旧的渠道，如果是多key且轮询，保留轮询索引信息
					if oldChannel.ChannelInfo.IsMultiKey && oldChannel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
						channel.ChannelInfo.MultiKeyPollingIndex = oldChannel.ChannelInfo.MultiKeyPollingIndex
					}
				}
			}
		}
	}
	channelsIDM = newChannelId2channel
	channel2advancedCustomConfig = newChannel2advancedCustomConfig
	channelSyncLock.Unlock()
	// Lock ordering: InvalidatePricingCache acquires updatePricingLock, and
	// GetPricing (holding updatePricingLock) nests channelSyncLock.RLock via
	// loadPricingAdvancedCustomConfigs. channelSyncLock MUST be released before
	// invalidating the pricing cache, otherwise the reversed order deadlocks.
	InvalidatePricingCache()
	rebuildTaskAliasView()
	common.SysLog(common.LogText("channels synced from database"))
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog(common.LogText("syncing channels from database"))
		InitChannelCache()
	}
}

// GetRandomSatisfiedChannel picks a channel for (group, model). Fork: with
// smart routing on (see common/smartroute) every enabled, non-over-budget
// candidate is ranked (healthy channels first, then a random draw) and retry
// walks that order; with it off, the upstream priority-tier + weighted-random
// selection (getRandomSatisfiedChannelLegacy) applies unchanged.
func GetRandomSatisfiedChannel(group string, model string, retry int, filters []dto.ChannelFilter) (*Channel, error) {
	return GetRandomSatisfiedChannelSeeded(group, model, retry, filters, "")
}

// GetRandomSatisfiedChannelSeeded is GetRandomSatisfiedChannel with a
// per-request seed (the request ID); see GetChannelSeeded.
func GetRandomSatisfiedChannelSeeded(group string, model string, retry int, filters []dto.ChannelFilter, seed string) (*Channel, error) {
	if !setting.SmartRoutingEnabled {
		return getRandomSatisfiedChannelLegacy(group, model, retry, filters)
	}

	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return GetChannelSeeded(group, model, retry, filters, seed)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	channels, _ := filterCandidateIDs(group2model2channels[group][model], model, filters)
	if len(channels) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		channels, _ = filterCandidateIDs(group2model2channels[group][normalizedModel], model, filters)
	}
	channels = filterChannelsByTokenBudget(channels)
	if len(channels) == 0 {
		return nil, nil
	}
	if len(channels) == 1 {
		if channel, ok := channelsIDM[channels[0]]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channels[0])
	}

	seen := make(map[int]struct{}, len(channels))
	candidates := make([]smartroute.Candidate, 0, len(channels))
	for _, channelId := range channels {
		if _, ok := seen[channelId]; ok {
			continue
		}
		if _, ok := channelsIDM[channelId]; !ok {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
		}
		seen[channelId] = struct{}{}
		// Price is deliberately 0 for every candidate here: group pricing
		// doesn't vary by which channel within the group serves the
		// request, so there's no real price signal to rank on — see
		// smartroute.Candidate.Price.
		candidates = append(candidates, smartroute.Candidate{ChannelId: channelId})
	}
	ranked := smartroute.RankChannels(candidates, model, seed)
	if len(ranked) == 0 {
		return nil, errors.New("channel not found")
	}
	if retry < 0 {
		retry = 0
	}
	if retry >= len(ranked) {
		retry = len(ranked) - 1
	}
	channel, ok := channelsIDM[ranked[retry]]
	if !ok {
		return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", ranked[retry])
	}
	return channel, nil
}

// getRandomSatisfiedChannelLegacy is the upstream selection — narrow to the
// single highest priority tier (or the tier retry indexes into), then
// weighted-random within it. Fork: candidates over their daily token budget
// are dropped first, so an over-budget channel is transparently skipped (and
// an all-over-budget group falls through to the next "auto" group).
func getRandomSatisfiedChannelLegacy(
	group string,
	model string,
	retry int,
	filters []dto.ChannelFilter,
) (*Channel, error) {
	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return getChannelLegacy(group, model, retry, filters)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	// First, try to find channels with the exact model name.
	channels, _ := filterCandidateIDs(group2model2channels[group][model], model, filters)

	// If no channels found, try to find channels with the normalized model name.
	if len(channels) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		channels, _ = filterCandidateIDs(group2model2channels[group][normalizedModel], model, filters)
	}

	channels = filterChannelsByTokenBudget(channels)
	if len(channels) == 0 {
		return nil, nil
	}

	if len(channels) == 1 {
		if channel, ok := channelsIDM[channels[0]]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channels[0])
	}

	uniquePriorities := make(map[int]bool)
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			uniquePriorities[int(channel.GetPriority())] = true
		} else {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
		}
	}
	var sortedUniquePriorities []int
	for priority := range uniquePriorities {
		sortedUniquePriorities = append(sortedUniquePriorities, priority)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(sortedUniquePriorities)))

	if retry >= len(uniquePriorities) {
		retry = len(uniquePriorities) - 1
	}
	targetPriority := int64(sortedUniquePriorities[retry])

	// get the priority for the given retry number
	var targetChannels []*Channel
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			if channel.GetPriority() == targetPriority {
				targetChannels = append(targetChannels, channel)
			}
		} else {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
		}
	}

	if len(targetChannels) == 0 {
		return nil, errors.New(fmt.Sprintf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority))
	}

	return PickWeightedChannel(targetChannels)
}

// PickWeightedChannel selects among channels at the same priority. A set
// with only zero weights is distributed uniformly.
func PickWeightedChannel(targetChannels []*Channel) (*Channel, error) {
	if len(targetChannels) == 0 {
		return nil, errors.New("no channel found")
	}
	sumWeight := 0
	for _, channel := range targetChannels {
		sumWeight += channel.GetWeight()
	}
	// smoothing factor and adjustment
	smoothingFactor := 1
	smoothingAdjustment := 0

	if sumWeight == 0 {
		// when all channels have weight 0, set sumWeight to the number of channels and set smoothing adjustment to 100
		// each channel's effective weight = 100
		sumWeight = len(targetChannels) * 100
		smoothingAdjustment = 100
	} else if sumWeight/len(targetChannels) < 10 {
		// when the average weight is less than 10, set smoothing factor to 100
		smoothingFactor = 100
	}

	// Calculate the total weight of all channels up to endIdx
	totalWeight := sumWeight * smoothingFactor

	// Generate a random value in the range [0, totalWeight)
	randomWeight := rand.Intn(totalWeight)

	// Find a channel based on its weight
	for _, channel := range targetChannels {
		randomWeight -= channel.GetWeight()*smoothingFactor + smoothingAdjustment
		if randomWeight < 0 {
			return channel, nil
		}
	}
	// return null if no channel is not found
	return nil, errors.New("channel not found")
}

// filterChannelsByRequestPathAndModel restricts candidates by request path and
// model. Only Advanced Custom (type 58) channels are path-checked: they are kept
// only when one of their configured routes matches requestPath and model. All
// other channel types always pass. When requestPath is empty, filtering is skipped.
// Caller must hold channelSyncLock (read lock). The cached slice is never mutated.
func filterChannelsByRequestPathAndModel(channels []int, requestPath string, model string) []int {
	if requestPath == "" || len(channels) == 0 {
		return channels
	}
	filtered := make([]int, 0, len(channels))
	for _, channelId := range channels {
		channel, ok := channelsIDM[channelId]
		if !ok {
			// keep it so the downstream consistency error is raised as before
			filtered = append(filtered, channelId)
			continue
		}
		if channel.Type != constant.ChannelTypeAdvancedCustom {
			filtered = append(filtered, channelId)
			continue
		}
		if config := channel2advancedCustomConfig[channelId]; config != nil && config.SupportsPathForModel(requestPath, model) {
			filtered = append(filtered, channelId)
		}
	}
	return filtered
}

// filterChannelsByTokenBudget peeks each candidate channel's accumulated
// daily (UTC calendar day) token usage and drops channels that are already
// at or over their configured dto.ChannelSettings.DailyTokenLimit.
// Peek-only: actual usage is recorded elsewhere, after a response completes,
// by service.RecordTokenRateLimitUsage. Channels without a configured limit
// (0) are never filtered. If the limiter backend errors (e.g. Redis briefly
// IsChannelOverDailyTokenBudget reports whether channel has already
// exhausted its own configured daily token budget (resets at 00:00 UTC).
// Shared by every channel-selection path — the memory-cache and DB-fallback
// group selections, and channel affinity's "is the sticky channel still
// usable" check — so a channel over budget is treated consistently
// everywhere it might get chosen, not just on a fresh selection. Fails open
// (reports false, i.e. "not over budget") when the global setting is off,
// the channel has no limit configured, or the usage lookup itself fails.
func IsChannelOverDailyTokenBudget(channel *Channel) bool {
	if !setting.ChannelDailyTokenLimitEnabled || channel == nil {
		return false
	}
	limitTokens := channel.GetSetting().DailyTokenLimit
	if limitTokens <= 0 {
		common.SysLog(fmt.Sprintf("[DEBUG] IsChannelOverDailyTokenBudget: channel %d has no daily_token_limit set, treating as unlimited", channel.Id))
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	count, err := limiter.PeekDailyTokens(ctx, setting.ChannelDailyTokenLimitKey(channel.Id))
	if err != nil {
		common.SysLog(fmt.Sprintf("daily token limit peek failed for channel %d, allowing through: %v", channel.Id, err))
		return false
	}
	over := count >= limitTokens
	common.SysLog(fmt.Sprintf("[DEBUG] IsChannelOverDailyTokenBudget: channel %d today's usage=%d limit=%d over=%v", channel.Id, count, limitTokens, over))
	return over
}

// unavailable), the channel is kept (fail open) so a limiter hiccup can't
// take every channel offline.
func filterChannelsByTokenBudget(channels []int) []int {
	if !setting.ChannelDailyTokenLimitEnabled || len(channels) == 0 {
		return channels
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	filtered := make([]int, 0, len(channels))
	for _, channelId := range channels {
		channel, ok := channelsIDM[channelId]
		if !ok {
			// keep it so the downstream consistency error is raised as before
			filtered = append(filtered, channelId)
			continue
		}
		limitTokens := channel.GetSetting().DailyTokenLimit
		if limitTokens <= 0 {
			filtered = append(filtered, channelId)
			continue
		}
		count, err := limiter.PeekDailyTokens(ctx, setting.ChannelDailyTokenLimitKey(channelId))
		if err != nil {
			common.SysLog(fmt.Sprintf("daily token limit peek failed for channel %d, allowing through: %v", channelId, err))
			filtered = append(filtered, channelId)
			continue
		}
		if count < limitTokens {
			filtered = append(filtered, channelId)
		}
	}
	return filtered
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	return &c.ChannelInfo, nil
}

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, channels := range model2channels {
				for i, channelId := range channels {
					if channelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(channels[:i], channels[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	if channel == nil {
		channelSyncLock.Unlock()
		return
	}

	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if oldChannel, ok := channelsIDM[channel.Id]; ok {
		logger.LogDebug(nil, "CacheUpdateChannel before: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, oldChannel.ChannelInfo.MultiKeyPollingIndex)
	}
	channelsIDM[channel.Id] = channel
	if channel2advancedCustomConfig == nil {
		channel2advancedCustomConfig = make(map[int]*kitdto.AdvancedCustomConfig)
	}
	delete(channel2advancedCustomConfig, channel.Id)
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			channel2advancedCustomConfig[channel.Id] = config
		}
	}
	logger.LogDebug(nil, "CacheUpdateChannel after: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)
	// Lock ordering: do NOT hold channelSyncLock while calling
	// InvalidatePricingCache. GetPricing acquires updatePricingLock first and then
	// channelSyncLock.RLock (via loadPricingAdvancedCustomConfigs); acquiring
	// updatePricingLock while holding channelSyncLock would be an AB-BA deadlock.
	channelSyncLock.Unlock()
	InvalidatePricingCache()
}
