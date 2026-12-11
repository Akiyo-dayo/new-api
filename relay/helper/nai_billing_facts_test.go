package helper

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestComputeNAIFacts(t *testing.T) {
	cases := []struct {
		name                         string
		body                         string
		width, height, pixels, steps int
		refs, vibes, units           int
		free                         bool
		anlasV4, anlasV5             int
	}{
		{"free size, default steps", `{"size":"832x1216"}`, 832, 1216, 1011712, 23, 0, 0, 17, true, 0, 0},
		{"1088x1920 matches the adapter's 51", `{"size":"1088x1920"}`, 1088, 1920, 2088960, 23, 0, 0, 34, false, 34, 51},
		{"1536x2048 matches the adapter's 77", `{"size":"1536x2048"}`, 1536, 2048, 3145728, 23, 0, 0, 51, false, 51, 77},
		{"2048x2048 matches the adapter's 102", `{"size":"2048x2048"}`, 2048, 2048, 4194304, 23, 0, 0, 68, false, 68, 102},
		{"50 steps at a free size", `{"size":"832x1216","parameters":{"steps":50}}`, 832, 1216, 1011712, 50, 0, 0, 33, false, 33, 50},
		{"references end V5's free generation", `{"parameters":{"character_reference":[{"image":"a"},{"image":"b"}]}}`, 0, 0, 1048576, 23, 2, 0, 17, true, 10, 36},
		{"single reference object", `{"parameters":{"character_reference":{"image":"a"}}}`, 0, 0, 1048576, 23, 1, 0, 17, true, 5, 31},
		{"native body", `{"input":"x","parameters":{"width":1024,"height":1536,"steps":28,"director_reference_images":["a"]}}`, 1024, 1536, 1572864, 28, 1, 0, 30, false, 35, 50},
		{"larger of size and native width/height", `{"size":"832x1216","parameters":{"width":1024,"height":1536}}`, 1024, 1536, 1572864, 23, 0, 0, 26, false, 26, 39},
		{"largest steps wins", `{"parameters":{"steps":20},"extra_fields":{"steps":40},"steps":30}`, 0, 0, 1048576, 40, 0, 0, 28, false, 28, 42},
		{"numeric string steps", `{"parameters":{"steps":"40"}}`, 0, 0, 1048576, 40, 0, 0, 28, false, 28, 42},
		{"auto size", `{"size":"auto"}`, 0, 0, 1048576, 23, 0, 0, 17, true, 0, 0},
		{"references and vibes in every place", `{"character_reference":["a"],"extra_fields":{"character_reference":["b"],"vibe_transfer":[{"image":"v"}]},"parameters":{"reference_image_multiple":["v1","v2"]}}`, 0, 0, 1048576, 23, 2, 3, 17, true, 10, 36},
		{"not json", `not json`, 0, 0, 1048576, 23, 0, 0, 17, true, 0, 0},
		{"fractional and negative values ignored", `{"size":"-5x9","parameters":{"steps":28.5,"width":-1,"height":1024}}`, 0, 0, 1048576, 23, 0, 0, 17, true, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			facts := computeNAIFacts([]byte(tc.body))
			require.Equal(t, naiFacts{
				Width: tc.width, Height: tc.height, Pixels: tc.pixels, Steps: tc.steps,
				Refs: tc.refs, Vibes: tc.vibes, Free: tc.free, Units: tc.units,
				AnlasV4: tc.anlasV4, AnlasV5: tc.anlasV5,
			}, facts)
		})
	}
}

// naiTestExpr has the shape of the production V5 price: one fixed price per
// Anlas bracket, times the image count.
const naiTestExpr = `(param("nai.anlas_v5") <= 0 ? tier("free", fixed(0.05)) : param("nai.anlas_v5") <= 30 ? tier("A30", fixed(0.15)) : param("nai.anlas_v5") <= 60 ? tier("A60", fixed(0.3)) : tier("A140", fixed(0.7))) * image_count`

func naiPriceFor(t *testing.T, c *gin.Context, info *relaycommon.RelayInfo) (float64, billingexpr.TraceResult) {
	t.Helper()
	require.True(t, exprUsesNAIFacts(naiTestExpr))
	input, err := ResolveIncomingBillingExprRequestInput(c, info, true)
	require.NoError(t, err)
	input, err = ResolveImageBillingRequestInput(c, info, input)
	require.NoError(t, err)
	input, err = withNAIFacts(c, input)
	require.NoError(t, err)
	cost, trace, err := billingexpr.RunExprByHashWithRequest(naiTestExpr, billingexpr.ExprHashString(naiTestExpr), billingexpr.TokenParams{}, input)
	require.NoError(t, err)
	return cost, trace
}

func TestNAIFactsPriceImageGenerations(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		body string
		cost float64
		tier string
	}{
		{"free", `{"model":"nai-diffusion-5-full","prompt":"x","size":"832x1216"}`, 50000, "free"},
		{"one reference", `{"model":"nai-diffusion-5-full","prompt":"x","size":"832x1216","parameters":{"character_reference":[{"image":"a"}]}}`, 300000, "A60"},
		{"large", `{"model":"nai-diffusion-5-full","prompt":"x","size":"1088x1920"}`, 300000, "A60"},
		{"two large images", `{"model":"nai-diffusion-5-full","prompt":"x","n":2,"size":"1088x1920"}`, 600000, "A60"},
		{"native shape", `{"model":"nai-diffusion-5-full","input":"x","prompt":"x","parameters":{"width":2048,"height":2048}}`, 700000, "A140"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", bytes.NewBufferString(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			request, err := GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesGenerations)
			require.NoError(t, err)
			cost, trace := naiPriceFor(t, c, &relaycommon.RelayInfo{Request: request})
			require.InDelta(t, tc.cost, cost, 0.001)
			require.Equal(t, tc.tier, trace.MatchedTier)
		})
	}
}

func TestNAIFactsPriceMultipartEdit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("model", "nai-diffusion-5-full"))
	require.NoError(t, writer.WriteField("prompt", "x"))
	require.NoError(t, writer.WriteField("size", "1024x1536"))
	require.NoError(t, writer.WriteField("parameters", `{"steps":40}`))
	part, err := writer.CreateFormFile("image", "a.png")
	require.NoError(t, err)
	_, _ = part.Write([]byte("not really a png"))
	require.NoError(t, writer.Close())

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", &body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	request, err := GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesEdits)
	require.NoError(t, err)

	facts := computeNAIFacts(naiFactsSource(c))
	require.Equal(t, 1572864, facts.Pixels)
	require.Equal(t, 40, facts.Steps)
	require.Equal(t, 62, facts.AnlasV5)
	cost, trace := naiPriceFor(t, c, &relaycommon.RelayInfo{Request: request})
	require.InDelta(t, 700000, cost, 0.001)
	require.Equal(t, "A140", trace.MatchedTier)
}

func TestNAIFactsChatBodyCannotSpoofFacts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"model":"nai-diffusion-5-full","messages":[{"role":"user","content":"x"}],"size":"2048x2048","nai":{"anlas_v5":0}}`)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(common.KeyRequestBody, body)
	info := &relaycommon.RelayInfo{RequestHeaders: map[string]string{"Content-Type": "application/json"}}

	input, err := ResolveIncomingBillingExprRequestInput(c, info, true)
	require.NoError(t, err)
	input, err = withNAIFacts(c, input)
	require.NoError(t, err)
	require.Equal(t, int64(102), gjson.GetBytes(input.Body, "nai.anlas_v5").Int())
	require.Equal(t, "2048x2048", gjson.GetBytes(input.Body, "size").String())
	// The client's own body is untouched; only the billing copy carries the facts.
	require.False(t, gjson.GetBytes(body, "nai.width").Exists())

	cost, trace := naiPriceFor(t, c, info)
	require.InDelta(t, 700000, cost, 0.001)
	require.Equal(t, "A140", trace.MatchedTier)
}

func TestNAIFactsOnlyForNAIExpressions(t *testing.T) {
	require.False(t, exprUsesNAIFacts(`tier("base", fixed(0.05)) * image_count`))
	require.True(t, exprUsesNAIFacts(`param("nai.free") == true ? tier("free", fixed(0.05)) : tier("paid", fixed(0.2))`))
}
