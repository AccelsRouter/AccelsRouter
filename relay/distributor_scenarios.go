package relay

import (
	"math"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/expr-lang/expr/ast"
)

// Evaluate both sides of literal tier boundaries, not just a single token.
// Never treat an unrecognized nonlinear formula or a truncated search as
// proof that a price is safe. The caller applies the missing-cost policy.
type priceScenarios struct {
	lengths, outputs, hits            []float64
	complete, conditional, outputTier bool
}

func distributorScenarios(input, output float64, exprs ...string) priceScenarios {
	s := priceScenarios{lengths: []float64{input}, outputs: []float64{0, output}, hits: []float64{0, input}, complete: true}
	for _, expr := range exprs {
		if expr == "" {
			continue
		}
		prog, err := billingexpr.CompileFromCache(expr)
		if err != nil {
			s.complete = false
			continue
		}
		ast.Find(prog.Node(), func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.ConditionalNode:
				s.conditional = true
			case *ast.CallNode:
				if fn, ok := n.Callee.(*ast.IdentifierNode); !ok || fn.Value != "tier" {
					s.complete = false
				}
			case *ast.BuiltinNode:
				s.complete = false
			case *ast.BinaryNode:
				switch n.Operator {
				case "+", "-", "&&", "||", "and", "or":
				case "*", "/":
					_, left := priceLiteral(n.Left)
					_, right := priceLiteral(n.Right)
					if !right && (n.Operator == "/" || !left) {
						s.complete = false
					}
				case "<", ">", "<=", ">=", "==", "!=":
					id, ok := n.Left.(*ast.IdentifierNode)
					v, literal := priceLiteral(n.Right)
					if !ok || !literal {
						id, ok = n.Right.(*ast.IdentifierNode)
						v, literal = priceLiteral(n.Left)
					}
					if !ok || !literal || v < 0 || v > common.MaxQuota {
						s.complete = false
						return false
					}
					for _, point := range []float64{math.Ceil(v) - 1, math.Ceil(v), math.Floor(v) + 1} {
						if point < 0 || point > common.MaxQuota {
							continue
						}
						switch id.Value {
						case "len":
							// Only probe the adjacent tier at an estimated boundary.
							// A distant tier is not a possible input size for this request.
							if point >= input && point <= input+1 {
								s.lengths = append(s.lengths, point)
							}
						case "c":
							s.outputTier = true
							if point <= output {
								s.outputs = append(s.outputs, point)
							}
						case "cr", "p":
							if point <= input {
								if id.Value == "p" {
									point = input - point
								}
								s.hits = append(s.hits, point)
							}
						default:
							s.complete = false
						}
					}
				default:
					s.complete = false
				}
			}
			return false
		})
	}
	for _, points := range []*[]float64{&s.lengths, &s.outputs, &s.hits} {
		slices.Sort(*points)
		*points = slices.Compact(*points)
	}
	return s
}

func priceLiteral(node ast.Node) (float64, bool) {
	switch n := node.(type) {
	case *ast.IntegerNode:
		return float64(n.Value), true
	case *ast.FloatNode:
		return n.Value, true
	}
	return 0, false
}

// Enumerate context and output tiers, including cache and modality prices.
// For non-affine expressions the midpoint can reveal a loss, but cannot
// certify a profit. Limit evaluation work independently of token counts.
func (s priceScenarios) evaluate(input float64, used map[string]bool, visit func(billingexpr.TokenParams) bool) bool {
	remaining := 256
	hits := s.hits
	if !used["cr"] {
		hits = []float64{0}
	} else if !s.complete && input > 1 {
		hits = append(slices.Clone(hits), math.Floor(input/2))
	}
	if !s.complete && len(s.outputs) > 1 {
		s.outputs = append(slices.Clone(s.outputs), math.Floor(s.outputs[len(s.outputs)-1]/2))
	}
	for _, length := range s.lengths {
		tierHits := hits
		if length > input && used["cr"] {
			tierHits = append(slices.Clone(hits), length)
		}
		for _, output := range s.outputs {
			base := billingexpr.TokenParams{Len: length, P: length, C: output}
			cases := []billingexpr.TokenParams{}
			for _, hit := range tierHits {
				p := base
				p.P -= hit
				p.CR = hit
				cases = append(cases, p)
				if len(cases) > remaining {
					break
				}
			}
			for _, key := range []string{"cc", "cc1h", "cc12h", "img", "img_cr", "ai", "img_o", "ao"} {
				if !used[key] {
					continue
				}
				p := base
				p.P = 0
				switch key {
				case "cc":
					p.CC = length
				case "cc1h":
					p.CC1h = length
				case "cc12h":
					p.CC12h = length
				case "img":
					p.Img = length
				case "img_cr":
					p.ImgCR = length
				case "ai":
					p.AI = length
				case "img_o":
					p.P, p.C, p.ImgO = length, 0, output
				case "ao":
					p.P, p.C, p.AO = length, 0, output
				}
				cases = append(cases, p)
			}
			for _, params := range cases {
				if remaining == 0 || !visit(params) {
					return false
				}
				remaining--
			}
		}
	}
	return s.complete
}

// Ratio tariffs charge all fresh input (including cache writes), cached
// reads and all output, regardless of the retail expression's modalities.
func ratioPurchaseCost(p billingexpr.TokenParams, input, completion, cache float64) float64 {
	cached := p.CR + p.ImgCR
	return input * 2 * (p.Len - cached + cache*cached + completion*(p.C+p.ImgO+p.AO))
}

// Reconstruct one physical usage sample so each tariff can independently
// fold unpriced categories back into text, exactly as at settlement.
func distributorSampleUsage(p billingexpr.TokenParams) dto.Usage {
	count := common.QuotaFromFloat
	usage := dto.Usage{PromptTokens: count(p.Len), CompletionTokens: count(p.C + p.ImgO + p.AO),
		PromptTokensDetails:    dto.InputTokenDetails{CachedTokens: count(p.CR + p.ImgCR), CacheWriteTokens: count(p.CC + p.CC12h), ImageTokens: count(p.Img + p.ImgCR), AudioTokens: count(p.AI)},
		CompletionTokenDetails: dto.OutputTokenDetails{ImageTokens: count(p.ImgO), AudioTokens: count(p.AO)}}
	if p.ImgCR > 0 {
		usage.PromptTokensDetails.CachedTokensDetails = &dto.CachedTokenDetails{ImageTokens: common.GetPointer(count(p.ImgCR))}
	}
	if p.CC12h > 0 {
		usage.PromptTokensDetails.CacheWriteTokensDetails = &dto.CacheWriteTokenDetails{TTL12hTokens: count(p.CC12h)}
	}
	if p.CC1h > 0 {
		usage.UsageSemantic = "anthropic"
		usage.PromptTokens = count(p.P)
		usage.ClaudeCacheCreation1hTokens = count(p.CC1h)
		usage.PromptTokensDetails.CachedCreationTokens = count(p.CC1h)
	}
	return usage
}
