package controller

import (
	"maps"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const customMiniMaxProvider = "MiniMax pricing page"

var (
	customMiniMaxStrike       = regexp.MustCompile(`~~[^~]*~~`)
	customMiniMaxContextUpper = regexp.MustCompile(`≤\s*([0-9]+(?:\.[0-9]+)?)\s*([kKmM]?)`)
	customMiniMaxPerChar      = regexp.MustCompile(`\$([0-9]+(?:\.[0-9]+)?)\s*/\s*M\s+characters`)
	customMiniMaxPerImage     = regexp.MustCompile(`\$([0-9]+(?:\.[0-9]+)?)\s+per\s+image`)
)

func parseCustomMiniMaxPricing(page []byte) (map[string]customVendorPrice, error) {
	var lines []string
	for line := range strings.SplitSeq(string(page), "\n") {
		trimmed := strings.TrimSpace(line)
		for strings.HasPrefix(trimmed, ">") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
		}
		lines = append(lines, trimmed)
	}
	cleaned := strings.NewReplacer(`\$`, "$", `\*`, "*").Replace(
		customMiniMaxStrike.ReplaceAllString(strings.Join(lines, "\n"), ""),
	)

	prices := make(map[string]customVendorPrice)
	llmTiers := make(map[string][]customVendorTier)

	for _, table := range parseCustomMarkdownTables(cleaned) {
		if strings.Contains(strings.ToLower(table.Caption), "priority") {
			continue
		}
		modelCol := customColumn(table.Header, "model")
		inputTextCol := customColumn(table.Header, "input text")
		inputImgCol := customColumn(table.Header, "input image")
		outputImgCol := customColumn(table.Header, "output image")
		inputCol := customColumn(table.Header, "input")
		outputCol := customColumn(table.Header, "output")
		cacheCol := customColumn(table.Header, "prompt caching read")
		priceCol := customColumn(table.Header, "price")

		switch {
		case modelCol >= 0 && inputTextCol >= 0 && inputImgCol >= 0 && outputImgCol >= 0:
			for _, row := range table.Rows {
				name := customMiniMaxModelName(customCell(row, modelCol))
				inText, ok1 := customFirstDollar(customCell(row, inputTextCol))
				inImg, ok2 := customFirstDollar(customCell(row, inputImgCol))
				outImg, ok3 := customFirstDollar(customCell(row, outputImgCol))
				if name == "" || !ok1 || !ok2 || !ok3 || inText <= 0 {
					continue
				}
				prices[name] = customVendorPrice{
					Provider: customMiniMaxProvider,
					Input:    inText,
					Output:   &outImg,
					Tiers: []customVendorTier{{
						Input:      inText,
						Output:     &outImg,
						ImageInput: &inImg,
					}},
				}
			}

		case modelCol >= 0 && inputCol >= 0 && outputCol >= 0:
			for _, row := range table.Rows {
				rawModel := customCell(row, modelCol)
				name := customMiniMaxModelName(rawModel)
				inVal, ok1 := customFirstDollar(customCell(row, inputCol))
				outVal, ok2 := customFirstDollar(customCell(row, outputCol))
				if name == "" || !ok1 || !ok2 || inVal <= 0 {
					continue
				}
				tier := customVendorTier{Input: inVal, Output: &outVal}
				if cacheCol >= 0 {
					if cr, ok := customFirstDollar(customCell(row, cacheCol)); ok {
						tier.CacheRead = &cr
					}
				}
				if m := customMiniMaxContextUpper.FindStringSubmatch(rawModel); m != nil {
					upper, _ := strconv.ParseFloat(m[1], 64)
					switch strings.ToLower(m[2]) {
					case "k":
						upper *= 1024
					case "m":
						upper *= 1024 * 1024
					}
					tier.Upper = upper
				}
				llmTiers[name] = append(llmTiers[name], tier)
			}

		case modelCol >= 0 && priceCol >= 0:
			for _, row := range table.Rows {
				rawModel := customCell(row, modelCol)
				cell := customCell(row, priceCol)
				if m := customMiniMaxPerImage.FindStringSubmatch(cell); m != nil {
					if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 {
						for field := range strings.FieldsSeq(strings.ReplaceAll(rawModel, "*", "")) {
							name := strings.ToLower(strings.TrimSpace(field))
							if name != "" {
								prices[name] = customVendorPrice{
									Provider: customMiniMaxProvider,
									Input:    v,
									Tiers:    []customVendorTier{{Usage: map[string]float64{"image_count": v}}},
								}
							}
						}
					}
					continue
				}
				name := customMiniMaxModelName(rawModel)
				if name == "" {
					continue
				}
				if m := customMiniMaxPerChar.FindStringSubmatch(cell); m != nil {
					if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 {
						if _, exists := prices[name]; !exists {
							prices[name] = customVendorPrice{
								Provider: customMiniMaxProvider,
								Input:    v,
								Tiers:    []customVendorTier{{Usage: map[string]float64{"characters": v}}},
							}
						}
					}
				}
			}
		}
	}

	maps.Copy(prices, customMiniMaxBuildLLMTiers(llmTiers))
	return customPageResult(prices)
}

func customMiniMaxBuildLLMTiers(byModel map[string][]customVendorTier) map[string]customVendorPrice {
	out := make(map[string]customVendorPrice, len(byModel))
	for name, list := range byModel {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Upper == 0 {
				return false
			}
			if list[j].Upper == 0 {
				return true
			}
			return list[i].Upper < list[j].Upper
		})
		if len(list) > 1 && list[0].Upper == 0 {
			continue
		}
		list[len(list)-1].Upper = 0
		first := list[0]
		price := customVendorPrice{
			Provider:  customMiniMaxProvider,
			Input:     first.Input,
			Output:    first.Output,
			CacheRead: first.CacheRead,
		}
		if len(list) > 1 {
			price.Tiers = list
		}
		out[name] = price
	}
	return out
}

func customMiniMaxModelName(cell string) string {
	cleaned := strings.NewReplacer("*", "", "`", "").Replace(cell)
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}
