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
