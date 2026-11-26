package helper

import (
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// NovelAI billing facts (Chisa fork, used by the nai-adapter channels).
//
// A billing expression that mentions "nai." can read these values with
// param("nai.<name>"). new-api derives them from the client's own request, never
// from anything the upstream reports, so the price is fixed before the call:
//
//	nai.width, nai.height  the requested size; 0 when the request names none
//	nai.pixels             width*height, or 1048576 when no size is given (the
//	                       adapter then picks a size of at most 1 MP)
//	nai.steps              the requested steps, or 23 (the adapter's default)
//	nai.refs               reference images: character_reference plus the native
//	                       director_reference_images
//	nai.vibes              vibe transfer images
//	nai.free               pixels <= 1048576 && steps <= 28, NovelAI's Opus free size
//	nai.units              ceil(2.951823174884865e-6*px + 5.753298233447344e-7*px*steps),
//	                       the novelai.net client's base Anlas for one image
//	nai.anlas_v4           Anlas NovelAI charges an Opus account for one V4/V4.5
//	                       image: (free ? 0 : max(units, 2)) + 5*refs
//	nai.anlas_v5           the same for V5 Full/Curated, where a reference also
//	                       ends the free generation:
//	                       (free && refs == 0 ? 0 : max(ceil(1.5*units), 2)) + 5*refs
//
// A value may sit in several places (the top-level size, parameters,
// extra_fields, the top level itself). When a client sends it twice the larger
// one is billed, so the price is never below what the adapter can run.
const (
	naiFreePixels   = 1048576
	naiFreeSteps    = 28
	naiDefaultSteps = 23
	naiRefAnlas     = 5
	naiMaxSide      = 1 << 16
)

type naiFacts struct {
	Width   int  `json:"width"`
	Height  int  `json:"height"`
	Pixels  int  `json:"pixels"`
	Steps   int  `json:"steps"`
	Refs    int  `json:"refs"`
	Vibes   int  `json:"vibes"`
	Free    bool `json:"free"`
	Units   int  `json:"units"`
	AnlasV4 int  `json:"anlas_v4"`
	AnlasV5 int  `json:"anlas_v5"`
}

// exprUsesNAIFacts keeps the facts off every other model's billing path.
func exprUsesNAIFacts(expr string) bool {
	return strings.Contains(expr, "nai.")
}

// withNAIFacts adds the facts of the client's request to the billing input
// under "nai", replacing anything a client sent under that name.
func withNAIFacts(c *gin.Context, input billingexpr.RequestInput) (billingexpr.RequestInput, error) {
	facts := computeNAIFacts(naiFactsSource(c))
	body := []byte("{}")
	if len(input.Body) > 0 && gjson.ValidBytes(input.Body) && gjson.ParseBytes(input.Body).IsObject() {
		body = append([]byte(nil), input.Body...)
	}
	out, err := sjson.SetBytes(body, "nai", facts)
	if err != nil {
		return input, err
	}
	input.Body = out
	return input, nil
}

// naiFactsSource returns the client's request as JSON: the body itself for a
// JSON request, or the scalar form fields of a multipart image edit.
func naiFactsSource(c *gin.Context) []byte {
	if c == nil || c.Request == nil {
		return nil
	}
	contentType := c.Request.Header.Get("Content-Type")
	if isJSONContentType(contentType) {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return nil
		}
		body, err := storage.Bytes()
		if err != nil {
			return nil
		}
		return body
	}
	if strings.Contains(strings.ToLower(contentType), "multipart/form-data") && c.Request.MultipartForm != nil {
		return naiSourceFromForm(c.Request.MultipartForm.Value)
	}
	return nil
}

// naiSourceFromForm mirrors what the adapter reads from a multipart request:
// size plus the JSON objects in the parameters and extra_fields fields.
func naiSourceFromForm(values map[string][]string) []byte {
	out := []byte("{}")
	first := func(key string) string {
		if list := values[key]; len(list) > 0 {
			return strings.TrimSpace(list[0])
		}
		return ""
	}
	if size := first("size"); size != "" {
		out, _ = sjson.SetBytes(out, "size", size)
	}
	for _, key := range []string{"parameters", "extra_fields"} {
		raw := first(key)
		if raw != "" && gjson.Valid(raw) && gjson.Parse(raw).IsObject() {
			out, _ = sjson.SetRawBytes(out, key, []byte(raw))
		}
	}
	return out
}

func computeNAIFacts(source []byte) naiFacts {
	facts := naiFacts{}
	var root gjson.Result
	if len(source) > 0 && gjson.ValidBytes(source) {
		root = gjson.ParseBytes(source)
	}
	if !root.IsObject() {
		root = gjson.Result{}
	}
	parameters := root.Get("parameters")
	if !parameters.IsObject() {
		parameters = gjson.Result{}
	}
	extraFields := root.Get("extra_fields")
	if !extraFields.IsObject() {
		extraFields = gjson.Result{}
	}

	if width, height, ok := parseNAISize(root.Get("size").String()); ok {
		facts.Width, facts.Height = width, height
	}
	if width, height := naiInt(parameters.Get("width")), naiInt(parameters.Get("height")); width > 0 && height > 0 && width*height > facts.Width*facts.Height {
		facts.Width, facts.Height = width, height
	}
	facts.Pixels = facts.Width * facts.Height
	if facts.Pixels == 0 {
		facts.Pixels = naiFreePixels
	}

	for _, place := range []gjson.Result{parameters, extraFields, root} {
		if steps := naiInt(place.Get("steps")); steps > facts.Steps {
			facts.Steps = steps
		}
		facts.Refs += naiCount(place.Get("character_reference")) + naiCount(place.Get("director_reference_images"))
		facts.Vibes += naiCount(place.Get("vibe_transfer")) + naiCount(place.Get("reference_image_multiple"))
	}
	if facts.Steps == 0 {
		facts.Steps = naiDefaultSteps
	}

	pixels := float64(facts.Pixels)
	facts.Units = int(math.Ceil(2951823174884865e-21*pixels + 5753298233447344e-22*pixels*float64(facts.Steps)))
	facts.Free = facts.Pixels <= naiFreePixels && facts.Steps <= naiFreeSteps
	refAnlas := naiRefAnlas * facts.Refs
	facts.AnlasV4 = refAnlas
	if !facts.Free {
		facts.AnlasV4 += max(facts.Units, 2)
	}
	facts.AnlasV5 = refAnlas
	if !facts.Free || facts.Refs > 0 {
		facts.AnlasV5 += max(int(math.Ceil(float64(facts.Units)*1.5)), 2)
	}
	return facts
}

// parseNAISize reads "WIDTHxHEIGHT"; "auto", "" and anything malformed give ok=false.
func parseNAISize(value string) (int, int, bool) {
	text := strings.ToLower(strings.TrimSpace(value))
	parts := strings.Split(text, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || width <= 0 || height <= 0 || width > naiMaxSide || height > naiMaxSide {
		return 0, 0, false
	}
	return width, height, true
}

// naiInt accepts a positive whole number, as a JSON number or a numeric string.
func naiInt(value gjson.Result) int {
	var number float64
	switch value.Type {
	case gjson.Number:
		number = value.Float()
	case gjson.String:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value.Str), 64)
		if err != nil {
			return 0
		}
		number = parsed
	default:
		return 0
	}
	if number <= 0 || number != math.Trunc(number) || number > naiMaxSide {
		return 0
	}
	return int(number)
}

// naiCount counts images in a list, or one for a single object or string.
func naiCount(value gjson.Result) int {
	switch {
	case value.IsArray():
		count := 0
		value.ForEach(func(_, item gjson.Result) bool {
			if item.Type != gjson.Null {
				count++
			}
			return true
		})
		return count
	case value.IsObject():
		return 1
	case value.Type == gjson.String && strings.TrimSpace(value.Str) != "":
		return 1
	}
	return 0
}
