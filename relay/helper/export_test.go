package helper

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

type NAIFactsForTest = naiFacts

func ComputeNAIFactsForTest(c *gin.Context) NAIFactsForTest {
	return computeNAIFacts(naiFactsSource(c))
}

func NAIPriceForTest(t *testing.T, c *gin.Context, info *relaycommon.RelayInfo) (float64, billingexpr.TraceResult) {
	t.Helper()
	return naiPriceFor(t, c, info)
}
