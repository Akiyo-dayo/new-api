package helper

import (
	"bytes"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// The per-Anlas expressions planned for the six NovelAI models, run through the same
// request resolution the relay uses before pre-consuming quota.
func TestPerAnlasPricingThroughRelayRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	exprs := map[string]struct {
		expr string
		free float64
		v5   bool
	}{
		"v5":  {`((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.03)) : tier("anlas", fixed((param("nai.anlas_v5") ?? 0) * 0.0045))) * image_count`, 0.03, true},
		"v45": {`((param("nai.anlas_v4") ?? 0) <= 0 ? tier("free", fixed(0.01)) : tier("anlas", fixed((param("nai.anlas_v4") ?? 0) * 0.0045))) * image_count`, 0.01, false},
	}
	bodies := []struct {
		body  string
		want5 float64 // yuan for V5 where a hand value is known, else -1
	}{
		{`{"model":"m","prompt":"x","size":"832x1216","steps":28}`, 0.03},
		{`{"model":"m","prompt":"x"}`, 0.03},
		{`{"model":"m","prompt":"x","size":"1472x832","steps":28}`, 0.162},
		{`{"model":"m","prompt":"x","size":"1216x832","steps":45}`, 0.2025},
		{`{"model":"m","prompt":"x","size":"1024x1536","steps":28}`, 0.2025},
		{`{"model":"m","prompt":"x","size":"1536x2048","steps":23}`, 0.3465},
		{`{"model":"m","prompt":"x","n":2,"size":"1472x832","steps":28}`, 0.324},
		{`{"model":"m","prompt":"x","size":"832x1216","steps":28,"parameters":{"character_reference":[{"image":"a"}]}}`, -1},
		{`{"model":"m","input":"x","prompt":"x","parameters":{"width":2048,"height":2048,"steps":50}}`, -1},
	}
	for name, e := range exprs {
		for _, b := range bodies {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", bytes.NewBufferString(b.body))
			c.Request.Header.Set("Content-Type", "application/json")
			request, err := GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesGenerations)
			require.NoError(t, err)
			info := &relaycommon.RelayInfo{Request: request}
			input, err := ResolveIncomingBillingExprRequestInput(c, info, true)
			require.NoError(t, err)
			input, err = ResolveImageBillingRequestInput(c, info, input)
			require.NoError(t, err)
			input, err = withNAIFacts(c, input)
			require.NoError(t, err)
			cost, trace, err := billingexpr.RunExprByHashWithRequest(e.expr, billingexpr.ExprHashString(e.expr), billingexpr.TokenParams{}, input)
			require.NoError(t, err, b.body)

			facts := computeNAIFacts(naiFactsSource(c))
			anlas := facts.AnlasV4
			if e.v5 {
				anlas = facts.AnlasV5
			}
			n := 1
			if trace.ImageCount != nil {
				n = *trace.ImageCount
			}
			want := e.free * float64(n)
			if anlas > 0 {
				want = float64(anlas) * 0.0045 * float64(n)
			}
			if e.v5 && b.want5 >= 0 {
				require.InDelta(t, b.want5, want, 1e-9, "hand value %s", b.body)
			}
			yuan := cost / 1_000_000
			require.InDelta(t, want, yuan, 1e-9, "%s %s", name, b.body)
			require.Equal(t, billingexpr.BillingUnitRequest, trace.BillingUnit)
			// quota the user is charged at group ratio 1 (QuotaPerUnit 500000 per yuan on this site)
			quota := billingexpr.QuotaRound(cost / 1_000_000 * common.QuotaPerUnit)
			require.Equal(t, int(math.Round(want*common.QuotaPerUnit)), quota)
			t.Logf("%-3s anlas=%-3d n=%d tier=%-5s yuan=%.4f quota=%d  %s", name, anlas, n, trace.MatchedTier, yuan, quota, b.body)
		}
	}
}
