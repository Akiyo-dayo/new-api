package gemini

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func buildTestPCMWav(sampleRate uint32, channels uint16, pcm []byte, extraChunk bool) []byte {
	var chunks bytes.Buffer

	chunks.WriteString("fmt ")
	_ = binary.Write(&chunks, binary.LittleEndian, uint32(16))
	_ = binary.Write(&chunks, binary.LittleEndian, uint16(1)) // Linear PCM
	_ = binary.Write(&chunks, binary.LittleEndian, channels)
	_ = binary.Write(&chunks, binary.LittleEndian, sampleRate)
	byteRate := sampleRate * uint32(channels) * 2
	_ = binary.Write(&chunks, binary.LittleEndian, byteRate)
	blockAlign := channels * 2
	_ = binary.Write(&chunks, binary.LittleEndian, blockAlign)
	_ = binary.Write(&chunks, binary.LittleEndian, uint16(16))

	if extraChunk {
		chunks.WriteString("JUNK")
		_ = binary.Write(&chunks, binary.LittleEndian, uint32(5))
		chunks.Write([]byte("hello"))
		chunks.WriteByte(0) // odd-sized chunk padding byte
	}

	chunks.WriteString("data")
	_ = binary.Write(&chunks, binary.LittleEndian, uint32(len(pcm)))
	chunks.Write(pcm)

	var out bytes.Buffer
	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(4+chunks.Len()))
	out.WriteString("WAVE")
	out.Write(chunks.Bytes())
	return out.Bytes()
}

func TestGeminiTTSNormalize_YTUThreePartWAVResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 1.0 second of 24kHz 16-bit mono PCM = 48000 bytes => 25 audio tokens.
	rawPCM := bytes.Repeat([]byte{0x12, 0x34}, 24000)
	wavBytes := buildTestPCMWav(24000, 1, rawPCM, false)
	wavB64 := base64.StdEncoding.EncodeToString(wavBytes)

	upstreamJSON := []byte(`{
		"candidates": [{
			"content": {
				"role": "model",
				"parts": [
					{"text": "[下载音频](https://apifilex.com/tmp/5d180de07db6e7907d54909abdf511d5.wav)"},
					{"fileData": {"mimeType": "audio/wav", "fileUri": "https://apifilex.com/tmp/5d180de07db6e7907d54909abdf511d5.wav"}},
					{"inlineData": {"mimeType": "audio/wav", "data": "` + wavB64 + `"}}
				]
			},
			"finishReason": "STOP",
			"index": 0
		}],
		"usageMetadata": {"promptTokenCount": 0, "candidatesTokenCount": 0, "totalTokenCount": 0},
		"modelVersion": "gemini-3.8-flash-tts"
	}`)

	var parsed dto.GeminiChatResponse
	require.NoError(t, common.Unmarshal(upstreamJSON, &parsed))

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gemini-3.8-flash-tts",
		},
		Request: &dto.GeminiChatRequest{
			GenerationConfig: dto.GeminiChatGenerationConfig{
				ResponseModalities: []string{"AUDIO"},
			},
		},
	}
	info.SetEstimatePromptTokens(12)

	normalizedBytes := normalizeGeminiNativeTTSResponse(info, upstreamJSON, &parsed)
	assert.NotContains(t, string(normalizedBytes), "apifilex.com")
	assert.NotContains(t, string(normalizedBytes), "fileData")
	assert.NotContains(t, string(normalizedBytes), "下载音频")

	// Verify RikkaHub-like strict schema: candidates[0].content.parts has exactly 1 part with inlineData.
	var wire map[string]any
	require.NoError(t, common.Unmarshal(normalizedBytes, &wire))
	assert.Equal(t, "gemini-3.8-flash-tts", wire["modelVersion"])

	cands := wire["candidates"].([]any)
	require.Len(t, cands, 1)
	cand0 := cands[0].(map[string]any)
	assert.Equal(t, "STOP", cand0["finishReason"])
	content0 := cand0["content"].(map[string]any)
	assert.Equal(t, "model", content0["role"])
	parts0 := content0["parts"].([]any)
	require.Len(t, parts0, 1)

	part0 := parts0[0].(map[string]any)
	require.Len(t, part0, 1)
	inline0 := part0["inlineData"].(map[string]any)
	assert.Equal(t, "audio/L16;codec=pcm;rate=24000", inline0["mimeType"])

	decodedPCM, err := base64.StdEncoding.DecodeString(inline0["data"].(string))
	require.NoError(t, err)
	assert.True(t, bytes.Equal(rawPCM, decodedPCM), "decoded PCM must equal raw PCM without 44-byte WAV header")

	// Verify NewAPI's own usage estimator now counts 25 real audio tokens instead of URL text tokens.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	usage := buildUsageFromGeminiResponse(c, info, &parsed)
	assert.Equal(t, 25, usage.CompletionTokens)
	assert.Equal(t, 25, usage.CompletionTokenDetails.AudioTokens)
}

func TestGeminiTTSNormalize_WAVWithExtraChunksAndStereo(t *testing.T) {
	rawPCM := bytes.Repeat([]byte{0x01, 0x02, 0x03, 0x04}, 100)
	wavBytes := buildTestPCMWav(48000, 2, rawPCM, true)
	wavB64 := base64.StdEncoding.EncodeToString(wavBytes)

	pcmB64, mimeOut, ok := unwrapLinearPCMWav("audio/x-wav", wavB64)
	require.True(t, ok)
	assert.Equal(t, "audio/L16;codec=pcm;rate=48000;channels=2", mimeOut)
	decoded, err := base64.StdEncoding.DecodeString(pcmB64)
	require.NoError(t, err)
	assert.Equal(t, rawPCM, decoded)
}

func TestGeminiTTSNormalize_OfficialL16AndNonTTSUntouched(t *testing.T) {
	rawPCM := bytes.Repeat([]byte{0x00, 0x01}, 120)
	pcmB64 := base64.StdEncoding.EncodeToString(rawPCM)
	officialJSON := []byte(`{"candidates":[{"content":{"role":"model","parts":[{"inlineData":{"mimeType":"audio/L16;codec=pcm;rate=24000","data":"` + pcmB64 + `"}}]}}],"modelVersion":"gemini-3.8-flash-tts"}`)

	var parsed dto.GeminiChatResponse
	require.NoError(t, common.Unmarshal(officialJSON, &parsed))
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gemini-3.8-flash-tts",
		},
		Request: &dto.GeminiChatRequest{
			GenerationConfig: dto.GeminiChatGenerationConfig{
				ResponseModalities: []string{"AUDIO"},
			},
		},
	}
	got := normalizeGeminiNativeTTSResponse(info, officialJSON, &parsed)
	assert.Equal(t, officialJSON, got, "already-official L16 single-part response must remain byte-identical")

	// Nil ChannelMeta & empty ResponseModalities must not panic.
	assert.False(t, isGeminiNativeAudioOnlyRequest(&relaycommon.RelayInfo{}))

	// Explicit ["TEXT", "AUDIO"] dual-modality must not drop text part.
	dualJSON := []byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"Transcript"},{"inlineData":{"mimeType":"audio/L16;codec=pcm;rate=24000","data":"` + pcmB64 + `"}}]}}],"modelVersion":"gemini-3.8-flash"}`)
	var dualParsed dto.GeminiChatResponse
	require.NoError(t, common.Unmarshal(dualJSON, &dualParsed))
	dualInfo := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gemini-3.8-flash",
		},
		Request: &dto.GeminiChatRequest{
			GenerationConfig: dto.GeminiChatGenerationConfig{
				ResponseModalities: []string{"TEXT", "AUDIO"},
			},
		},
	}
	gotDual := normalizeGeminiNativeTTSResponse(dualInfo, dualJSON, &dualParsed)
	assert.Equal(t, dualJSON, gotDual, "explicit TEXT+AUDIO request must preserve text part")
}
