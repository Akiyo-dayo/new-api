package billingexpr_test

import (
	"math"
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
)

const perAnlasExpr = `((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.03)) : tier("anlas", fixed((param("nai.anlas_v5") ?? 0) * 0.0045))) * image_count`

func runPerAnlas(t *testing.T, body string, n int) (float64, billingexpr.TraceResult, error) {
	t.Helper()
	return billingexpr.RunExprWithRequest(perAnlasExpr, billingexpr.TokenParams{}, billingexpr.RequestInput{Body: []byte(body), ImageCount: &n})
}

func TestComputedFixedChargesPerRequestFact(t *testing.T) {
	cases := []struct {
		body string
		n    int
		want float64
		tier string
	}{
		{`{"nai":{"anlas_v5":0}}`, 1, 0.03, "free"},
		{`{}`, 1, 0.03, "free"},
		{`{"nai":{"anlas_v5":1}}`, 1, 0.0045, "anlas"},
		{`{"nai":{"anlas_v5":36}}`, 1, 0.162, "anlas"},
		{`{"nai":{"anlas_v5":45}}`, 1, 0.2025, "anlas"},
		{`{"nai":{"anlas_v5":201}}`, 1, 0.9045, "anlas"},
		{`{"nai":{"anlas_v5":36}}`, 4, 0.648, "anlas"},
	}
	for _, c := range cases {
		got, trace, err := runPerAnlas(t, c.body, c.n)
		if err != nil {
			t.Fatalf("%s: %v", c.body, err)
		}
		if math.Abs(got/1e6-c.want) > 1e-9 || trace.MatchedTier != c.tier || trace.BillingUnit != billingexpr.BillingUnitRequest {
			t.Errorf("%s x%d: got %v %s %s, want %v %s", c.body, c.n, got/1e6, trace.MatchedTier, trace.BillingUnit, c.want, c.tier)
		}
		if trace.FixedPrice == nil || math.Abs(*trace.FixedPrice*float64(c.n)-c.want) > 1e-9 {
			t.Errorf("%s: trace fixed price %v", c.body, trace.FixedPrice)
		}
	}
	if !billingexpr.UsesFixedPricing(perAnlasExpr) {
		t.Fatal("per-Anlas expression must count as fixed pricing")
	}
}

func TestComputedFixedRejectsBadResultsAtRunTime(t *testing.T) {
	for _, body := range []string{`{"nai":{"anlas_v5":-3}}`, `{"nai":{"anlas_v5":1e308}}`} {
		// -3 passes the <= 0 test as "free"; use a bare computed tier to reach fixed().
		expr := `tier("anlas", fixed((param("nai.anlas_v5") ?? 0) * 0.0045))`
		n := 1
		if _, _, err := billingexpr.RunExprWithRequest(expr, billingexpr.TokenParams{}, billingexpr.RequestInput{Body: []byte(body), ImageCount: &n}); err == nil {
			t.Errorf("%s: expected an error", body)
		}
	}
}

func TestComputedFixedOnlyFromRequestFacts(t *testing.T) {
	for _, expr := range []string{
		`tier("bad", fixed(p))`,
		`tier("bad", fixed(param("n") * p))`,
		`tier("bad", fixed(0.01 + 0.02))`,
		`tier("bad", fixed(param("n") * image_count))`,
		`tier("bad", fixed(u("seconds") * 0.1))`,
		`tier("bad", fixed(param("n") * fixed(0.01)))`,
	} {
		if _, _, err := billingexpr.RunExpr(expr, billingexpr.TokenParams{}); err == nil {
			t.Errorf("%s: expected a compile error", expr)
		}
	}
	for _, expr := range []string{
		`tier("ok", fixed((param("n") ?? 0) * 0.01))`,
		`tier("ok", fixed(max(param("n") ?? 0, 2) * 0.01))`,
		`tier("ok", fixed(header("x-units") == "big" ? 0.2 : 0.1))`,
	} {
		if _, err := billingexpr.CompileFromCache(expr); err != nil {
			t.Errorf("%s: %v", expr, err)
		}
	}
}

func TestScaleExprByMultiplierPreservesFixedTreeInvariants(t *testing.T) {
	n3 := 3
	n4 := 4
	cases := []struct {
		name       string
		expr       string
		multiplier float64
		wantExpr   string
		tokens     billingexpr.TokenParams
		req        billingexpr.RequestInput
		wantRaw    float64
	}{
		{
			name:       "literal fixed tier",
			expr:       `tier("default", fixed(0.01))`,
			multiplier: 0.85,
			wantExpr:   `tier("default", fixed(0.0085))`,
			wantRaw:    0.0085 * 1e6,
		},
		{
			name:       "v1 fixed tier with outer image_count",
			expr:       `v1:tier("default", fixed(0.02)) * image_count`,
			multiplier: 0.5,
			wantExpr:   `v1:tier("default", fixed(0.01)) * image_count`,
			req:        billingexpr.RequestInput{ImageCount: &n3},
			wantRaw:    0.03 * 1e6,
		},
		{
			name:       "unicode tier name with request probe multiplier",
			expr:       `(header("x-hd") == "1" ? 2 : 1) * tier("标准档", fixed(0.04))`,
			multiplier: 0.75,
			wantExpr:   `(header("x-hd") == "1" ? 2 : 1) * tier("标准档", fixed(0.03))`,
			req:        billingexpr.RequestInput{Headers: map[string]string{"X-HD": "1"}},
			wantRaw:    0.06 * 1e6,
		},
		{
			name:       "computed per-Anlas conditional fixed tree",
			expr:       perAnlasExpr,
			multiplier: 0.85,
			wantExpr:   `((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.0255)) : tier("anlas", fixed(((param("nai.anlas_v5") ?? 0) * 0.0045) * 0.85))) * image_count`,
			req:        billingexpr.RequestInput{Body: []byte(`{"nai":{"anlas_v5":36}}`), ImageCount: &n4},
			wantRaw:    36 * 0.0045 * 0.85 * 4 * 1e6,
		},
		{
			name:       "mixed fixed and token conditional tree",
			expr:       `param("mode") == "img" ? tier("img", fixed(0.02)) : tier("txt", p * 2 + c * 10)`,
			multiplier: 0.5,
			wantExpr:   `param("mode") == "img" ? tier("img", fixed(0.01)) : tier("txt", (p * 2 + c * 10) * 0.5)`,
			tokens:     billingexpr.TokenParams{P: 1000, C: 1000},
			req:        billingexpr.RequestInput{Body: []byte(`{"mode":"txt"}`)},
			wantRaw:    6000,
		},
		{
			name:       "ordinary non-fixed token expression",
			expr:       `v1:tier("default", p * 10 + c * 30)`,
			multiplier: 0.85,
			wantExpr:   `v1:(tier("default", p * 10 + c * 30)) * 0.85`,
			tokens:     billingexpr.TokenParams{P: 1000, C: 1000},
			wantRaw:    34000,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scaled, err := billingexpr.ScaleExprByMultiplier(tc.expr, tc.multiplier)
			if err != nil {
				t.Fatalf("ScaleExprByMultiplier failed: %v", err)
			}
			if scaled != tc.wantExpr {
				t.Fatalf("got expr %q, want %q", scaled, tc.wantExpr)
			}
			if _, err := billingexpr.CompileFromCache(scaled); err != nil {
				t.Fatalf("CompileFromCache rejected scaled expr %q: %v", scaled, err)
			}
			got, _, err := billingexpr.RunExprWithRequest(scaled, tc.tokens, tc.req)
			if err != nil {
				t.Fatalf("RunExprWithRequest failed on %q: %v", scaled, err)
			}
			if math.Abs(got-tc.wantRaw) > 1e-6 {
				t.Fatalf("got raw cost %v, want %v", got, tc.wantRaw)
			}
		})
	}

	// Edge cases: empty expression, multiplier == 1 fast-path, backtick raw strings, and line/block comments
	if _, err := billingexpr.ScaleExprByMultiplier("   ", 0.5); err == nil {
		t.Fatal("expected error for empty expression")
	}
	if _, err := billingexpr.ScaleExprByMultiplier("v1:   ", 0.5); err == nil {
		t.Fatal("expected error for empty v1 expression")
	}
	sameExpr := `tier("default", fixed(0.03))`
	if got, err := billingexpr.ScaleExprByMultiplier(sameExpr, 1); err != nil || got != sameExpr {
		t.Fatalf("multiplier == 1 should return unchanged expression, got %q err=%v", got, err)
	}
	commentedTokenExpr := "tier(`a,b)`, p * 10) // line comment"
	scaledCommented, err := billingexpr.ScaleExprByMultiplier(commentedTokenExpr, 0.5)
	if err != nil {
		t.Fatalf("commented token expr scaling failed: %v", err)
	}
	if got, _, err := billingexpr.RunExpr(scaledCommented, billingexpr.TokenParams{P: 1000}); err != nil || math.Abs(got-5000) > 1e-6 {
		t.Fatalf("commented token expr run got %v err=%v", got, err)
	}
	backtickFixedExpr := "tier(`tier(,),name`, /* comment, ) */ fixed(0.04))"
	scaledBacktick, err := billingexpr.ScaleExprByMultiplier(backtickFixedExpr, 0.5)
	if err != nil {
		t.Fatalf("backtick fixed expr scaling failed: %v", err)
	}
	if got, _, err := billingexpr.RunExpr(scaledBacktick, billingexpr.TokenParams{}); err != nil || math.Abs(got-0.02*1e6) > 1e-6 {
		t.Fatalf("backtick fixed expr run got %v err=%v", got, err)
	}

	// IsAlwaysZeroFixedPricing verification
	for _, zeroExpr := range []string{
		`tier("user_override", fixed(0))`,
		`v1:tier("image", fixed(0)) * image_count`,
		`(header("x-hd") == "1" ? 2 : 1) * tier("free", fixed(0)) * image_count`,
		`param("hd") == true ? tier("hd", fixed(0)) : tier("sd", fixed(0))`,
	} {
		if !billingexpr.IsAlwaysZeroFixedPricing(zeroExpr) {
			t.Fatalf("expected IsAlwaysZeroFixedPricing(%q) == true", zeroExpr)
		}
	}
	for _, nonZeroExpr := range []string{
		`tier("paid", fixed(0.01))`,
		`param("hd") == true ? tier("hd", fixed(0.02)) : tier("free", fixed(0))`,
		`param("img") == true ? tier("free", fixed(0)) : tier("txt", p * 2)`,
		`tier("anlas", fixed((param("n") ?? 0) * 0.01))`,
		`tier("free_tok", p * 0)`,
	} {
		if billingexpr.IsAlwaysZeroFixedPricing(nonZeroExpr) {
			t.Fatalf("expected IsAlwaysZeroFixedPricing(%q) == false", nonZeroExpr)
		}
	}
}
