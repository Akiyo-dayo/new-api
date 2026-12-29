package billingexpr

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/shopspring/decimal"
)

// UsesFixedPricing includes unselected branches, even when compilation later
// optimizes them away. Hosts use it to reject unsupported billing entrances.
func UsesFixedPricing(expression string) bool {
	return UsesFixedPricingByHash(expression, ExprHashString(expression))
}

// UsesFixedPricingByHash avoids hashing an expression already in a snapshot.
func UsesFixedPricingByHash(expression, hash string) bool {
	entry, err := compileEntryFromCacheByHash(expression, hash)
	return err == nil && entry.fixedPricing
}

// IsAlwaysZeroFixedPricing reports whether expression is a valid fixed-pricing
// tree in which every tier leaf has a literal fixed(0) amount, so every
// possible execution charges 0 regardless of image_count or request multipliers.
func IsAlwaysZeroFixedPricing(expression string) bool {
	return IsAlwaysZeroFixedPricingByHash(expression, ExprHashString(expression))
}

// IsAlwaysZeroFixedPricingByHash avoids re-hashing an expression in a snapshot.
func IsAlwaysZeroFixedPricingByHash(expression, hash string) bool {
	if !UsesFixedPricingByHash(expression, hash) {
		return false
	}
	_, body := ParseExprVersion(expression)
	tree, err := parser.Parse(body)
	if err != nil || tree == nil || tree.Node == nil {
		return false
	}
	return isAlwaysZeroFixedNode(tree.Node)
}

func isAlwaysZeroFixedNode(node ast.Node) bool {
	switch part := node.(type) {
	case *ast.ConditionalNode:
		if containsPricingMarker(part.Cond) {
			return false
		}
		return isAlwaysZeroFixedNode(part.Exp1) && isAlwaysZeroFixedNode(part.Exp2)
	case *ast.BinaryNode:
		if part.Operator != "*" {
			return false
		}
		if isRequestPriceMultiplier(part.Right) {
			return isAlwaysZeroFixedNode(part.Left)
		}
		if isRequestPriceMultiplier(part.Left) {
			return isAlwaysZeroFixedNode(part.Right)
		}
	case *ast.CallNode:
		callee, ok := part.Callee.(*ast.IdentifierNode)
		if !ok || callee.Value != "tier" || len(part.Arguments) != 2 || containsPricingMarker(part.Arguments[0]) {
			return false
		}
		fixedCall, ok := part.Arguments[1].(*ast.CallNode)
		if !ok {
			return false
		}
		fn, direct := fixedCall.Callee.(*ast.IdentifierNode)
		if !direct || fn.Value != "fixed" || len(fixedCall.Arguments) != 1 {
			return false
		}
		amount, literal := requestRuleNumber(fixedCall.Arguments[0])
		return literal && amount == 0
	}
	return false
}

func containsPricingMarker(node ast.Node) bool {
	return ast.Find(node, func(part ast.Node) bool {
		identifier, ok := part.(*ast.IdentifierNode)
		return ok && (identifier.Value == "tier" || identifier.Value == "fixed")
	}) != nil
}

func isRequestPriceMultiplier(node ast.Node) bool {
	if identifier, ok := node.(*ast.IdentifierNode); ok && identifier.Value == "image_count" {
		return true
	}
	conditional, ok := node.(*ast.ConditionalNode)
	if !ok || !usesRequestProbe(conditional.Cond) || containsPricingMarker(conditional.Cond) {
		return false
	}
	multiplier, multiplierOK := requestRuleNumber(conditional.Exp1)
	fallback, fallbackOK := requestRuleNumber(conditional.Exp2)
	return multiplierOK && fallbackOK && fallback == 1 && multiplier >= 0 && !math.IsNaN(multiplier) && !math.IsInf(multiplier, 0)
}

// fixedAmountForbidden names what a computed fixed amount may not read: token and
// usage counts (they are unknown before the call, so the price would not be fixed),
// the image multiplier (it belongs outside the tier) and other pricing markers.
var fixedAmountForbidden = map[string]bool{
	"p": true, "c": true, "len": true, "cr": true, "cc": true, "cc1h": true,
	"img": true, "img_cr": true, "img_o": true, "ai": true, "ao": true,
	"u": true, "has": true, "image_count": true, "tier": true, "fixed": true,
}

// isRequestFactAmount accepts a computed per-request price such as
// fixed((param("nai.anlas_v5") ?? 0) * 0.0045): it must read the client's
// request (param or header) and nothing that is only known after the call.
// Chisa fork addition; the run-time fixed() rejects a negative or non-finite result.
func isRequestFactAmount(node ast.Node) bool {
	readsRequest := false
	forbidden := ast.Find(node, func(part ast.Node) bool {
		identifier, ok := part.(*ast.IdentifierNode)
		if !ok {
			return false
		}
		if identifier.Value == "param" || identifier.Value == "header" {
			readsRequest = true
		}
		return fixedAmountForbidden[identifier.Value]
	}) != nil
	return readsRequest && !forbidden
}

// validateFixedPricingTree enforces one pricing leaf per execution. Without
// this invariant, adding two tiers or multiplying a fixed price by tokens
// would make both the request charge and its billing-unit trace ambiguous.
func validateFixedPricingTree(node ast.Node) error {
	switch part := node.(type) {
	case *ast.ConditionalNode:
		if containsPricingMarker(part.Cond) {
			break
		}
		if err := validateFixedPricingTree(part.Exp1); err != nil {
			return err
		}
		return validateFixedPricingTree(part.Exp2)
	case *ast.BinaryNode:
		if part.Operator != "*" {
			break
		}
		if isRequestPriceMultiplier(part.Right) {
			return validateFixedPricingTree(part.Left)
		}
		if isRequestPriceMultiplier(part.Left) {
			return validateFixedPricingTree(part.Right)
		}
	case *ast.CallNode:
		callee, ok := part.Callee.(*ast.IdentifierNode)
		if !ok || callee.Value != "tier" || len(part.Arguments) != 2 || containsPricingMarker(part.Arguments[0]) {
			break
		}
		price := part.Arguments[1]
		fixed, ok := price.(*ast.CallNode)
		if ok {
			function, direct := fixed.Callee.(*ast.IdentifierNode)
			if direct && function.Value == "fixed" && len(fixed.Arguments) == 1 {
				amount, literal := requestRuleNumber(fixed.Arguments[0])
				if literal && amount >= 0 && !math.IsNaN(amount) && !math.IsInf(amount*1_000_000, 0) {
					return nil
				}
				if !literal && isRequestFactAmount(fixed.Arguments[0]) {
					return nil
				}
				return fmt.Errorf("fixed price must be a finite, non-negative numeric literal with a finite v1 value, or an amount computed from request params (e.g. fixed(param(\"n\") * 0.01))")
			}
		}
		if !containsPricingMarker(price) {
			return nil
		}
	}
	return fmt.Errorf("fixed pricing requires tier(name, fixed(amount)) leaves, conditional tiers and request multipliers; token and fixed charges cannot be combined in one leaf")
}

type runeSpanEdit struct {
	from        int
	to          int
	replacement string
}

func scanCallArgSpans(runes []rune, identEnd int) ([][2]int, bool) {
	i := identEnd
	for i < len(runes) {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		if runes[i] == '#' || (runes[i] == '/' && i+1 < len(runes) && runes[i+1] == '/') {
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			continue
		}
		if runes[i] == '/' && i+1 < len(runes) && runes[i+1] == '*' {
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			if i+1 >= len(runes) {
				return nil, false
			}
			i += 2
			continue
		}
		break
	}
	if i >= len(runes) || runes[i] != '(' {
		return nil, false
	}
	i++
	argStart := i
	depth := 1
	var spans [][2]int
	for i < len(runes) {
		ch := runes[i]
		if ch == '"' || ch == '\'' {
			quote := ch
			i++
			for i < len(runes) {
				if runes[i] == '\\' {
					i += 2
					continue
				}
				if runes[i] == quote {
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == '`' {
			i++
			for i < len(runes) {
				if runes[i] == '`' {
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == '#' || (ch == '/' && i+1 < len(runes) && runes[i+1] == '/') {
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < len(runes) && runes[i+1] == '*' {
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			if i+1 >= len(runes) {
				return nil, false
			}
			i += 2
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth == 0 {
				if i > argStart || len(spans) > 0 {
					spans = append(spans, [2]int{argStart, i})
				}
				return spans, true
			}
		case ',':
			if depth == 1 {
				spans = append(spans, [2]int{argStart, i})
				argStart = i + 1
			}
		}
		i++
	}
	return nil, false
}

func collectFixedPricingMultiplierEdits(node ast.Node, runes []rune, mult decimal.Decimal, edits *[]runeSpanEdit) error {
	multStr := mult.String()
	switch part := node.(type) {
	case *ast.ConditionalNode:
		if containsPricingMarker(part.Cond) {
			break
		}
		if err := collectFixedPricingMultiplierEdits(part.Exp1, runes, mult, edits); err != nil {
			return err
		}
		return collectFixedPricingMultiplierEdits(part.Exp2, runes, mult, edits)
	case *ast.BinaryNode:
		if part.Operator != "*" {
			break
		}
		if isRequestPriceMultiplier(part.Right) {
			return collectFixedPricingMultiplierEdits(part.Left, runes, mult, edits)
		}
		if isRequestPriceMultiplier(part.Left) {
			return collectFixedPricingMultiplierEdits(part.Right, runes, mult, edits)
		}
	case *ast.CallNode:
		callee, ok := part.Callee.(*ast.IdentifierNode)
		if !ok || callee.Value != "tier" || len(part.Arguments) != 2 || containsPricingMarker(part.Arguments[0]) {
			break
		}
		price := part.Arguments[1]
		if fixedCall, ok := price.(*ast.CallNode); ok {
			if fn, direct := fixedCall.Callee.(*ast.IdentifierNode); direct && fn.Value == "fixed" && len(fixedCall.Arguments) == 1 {
				spans, ok := scanCallArgSpans(runes, fn.Location().To)
				if !ok || len(spans) != 1 {
					return fmt.Errorf("failed to locate fixed() argument span")
				}
				argSpan := spans[0]
				if amount, literal := requestRuleNumber(fixedCall.Arguments[0]); literal {
					scaled := decimal.NewFromFloat(amount).Mul(mult).String()
					*edits = append(*edits, runeSpanEdit{
						from:        argSpan[0],
						to:          argSpan[1],
						replacement: scaled,
					})
					return nil
				}
				if isRequestFactAmount(fixedCall.Arguments[0]) {
					inner := strings.TrimSpace(string(runes[argSpan[0]:argSpan[1]]))
					*edits = append(*edits, runeSpanEdit{
						from:        argSpan[0],
						to:          argSpan[1],
						replacement: fmt.Sprintf("(%s) * %s", inner, multStr),
					})
					return nil
				}
				return fmt.Errorf("unsupported fixed() argument for multiplier scaling")
			}
		}
		if !containsPricingMarker(price) {
			spans, ok := scanCallArgSpans(runes, callee.Location().To)
			if !ok || len(spans) != 2 {
				return fmt.Errorf("failed to locate tier() price span")
			}
			priceSpan := spans[1]
			inner := strings.TrimSpace(string(runes[priceSpan[0]:priceSpan[1]]))
			*edits = append(*edits, runeSpanEdit{
				from:        priceSpan[0],
				to:          priceSpan[1],
				replacement: fmt.Sprintf(" (%s) * %s", inner, multStr),
			})
			return nil
		}
	}
	return fmt.Errorf("cannot scale invalid fixed pricing tree")
}

// ScaleExprByMultiplier rewrites a tiered billing expression to reflect a
// per-user model price multiplier while keeping fixed(...) trees valid for both
// Go compilation and Model Square's frontend parser.
func ScaleExprByMultiplier(exprStr string, multiplier float64) (string, error) {
	if multiplier < 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return "", fmt.Errorf("multiplier must be finite and non-negative, got %v", multiplier)
	}
	prefix := ""
	body := exprStr
	if after, hasPrefix := strings.CutPrefix(body, "v1:"); hasPrefix {
		prefix = "v1:"
		body = after
	}
	if strings.TrimSpace(body) == "" {
		return "", fmt.Errorf("expression cannot be empty")
	}
	if multiplier == 1 {
		if _, err := CompileFromCache(exprStr); err != nil {
			return "", err
		}
		return exprStr, nil
	}
	multDec := decimal.NewFromFloat(multiplier)
	if !UsesFixedPricing(exprStr) {
		rewritten := fmt.Sprintf("%s(%s) * %s", prefix, body, multDec.String())
		if strings.Contains(body, "//") || strings.Contains(body, "#") {
			rewritten = fmt.Sprintf("%s(%s\n) * %s", prefix, body, multDec.String())
		}
		if _, err := CompileFromCache(rewritten); err != nil {
			return "", err
		}
		return rewritten, nil
	}

	tree, err := parser.Parse(body)
	if err != nil {
		return "", fmt.Errorf("expr parse error: %w", err)
	}
	runes := []rune(body)
	var edits []runeSpanEdit
	if err := collectFixedPricingMultiplierEdits(tree.Node, runes, multDec, &edits); err != nil {
		return "", err
	}
	sort.Slice(edits, func(i, j int) bool {
		return edits[i].from < edits[j].from
	})

	var sb strings.Builder
	cursor := 0
	for _, edit := range edits {
		if edit.from < cursor || edit.to < edit.from || edit.to > len(runes) {
			return "", fmt.Errorf("overlapping or out-of-bounds span edit [%d, %d)", edit.from, edit.to)
		}
		sb.WriteString(string(runes[cursor:edit.from]))
		sb.WriteString(edit.replacement)
		cursor = edit.to
	}
	sb.WriteString(string(runes[cursor:]))

	rewritten := prefix + sb.String()
	if _, err := CompileFromCache(rewritten); err != nil {
		return "", err
	}
	return rewritten, nil
}
