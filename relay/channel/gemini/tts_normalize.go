package gemini

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"mime"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// isDedicatedGeminiTTSModel reports whether model is a Gemini *-tts model
// (ignoring optional @channel suffix).
func isDedicatedGeminiTTSModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if idx := strings.IndexByte(m, '@'); idx >= 0 {
		m = m[:idx]
	}
	return strings.HasSuffix(m, "-tts") || strings.Contains(m, "-tts-")
}

// isGeminiNativeAudioOnlyRequest reports whether the native Gemini request
// expects audio-only output (generationConfig.responseModalities == ["AUDIO"],
// or omitted responseModalities on a dedicated *-tts model).
// Requests explicitly asking for dual modalities (e.g. ["TEXT", "AUDIO"])
// return false so requested text parts are preserved.
func isGeminiNativeAudioOnlyRequest(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	if req, ok := info.Request.(*dto.GeminiChatRequest); ok && req != nil && len(req.GenerationConfig.ResponseModalities) > 0 {
		hasAudio := false
		hasNonAudio := false
		for _, mod := range req.GenerationConfig.ResponseModalities {
			upper := strings.ToUpper(strings.TrimSpace(mod))
			if upper == "" {
				continue
			}
			if upper == "AUDIO" {
				hasAudio = true
			} else {
				hasNonAudio = true
			}
		}
		return hasAudio && !hasNonAudio
	}
	upstream := ""
	if info.ChannelMeta != nil {
		upstream = info.UpstreamModelName
	}
	return isDedicatedGeminiTTSModel(upstream) || isDedicatedGeminiTTSModel(info.GetOriginModelName())
}

func isGeminiAudioMimeType(rawMime string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(rawMime))
	return strings.HasPrefix(trimmed, "audio/")
}

// unwrapLinearPCMWav strips the RIFF/WAVE container from standard 16-bit
// Linear PCM WAV inlineData payloads (commonly returned by Flow / AI Studio
// reverse proxies) and normalizes mimeType to Google's official Gemini TTS
// wire format ("audio/L16;codec=pcm;rate=<rate>").
func unwrapLinearPCMWav(rawMime string, b64Data string) (pcmBase64 string, normalizedMime string, ok bool) {
	mediaType, _, _ := mime.ParseMediaType(rawMime)
	isWavMime := mediaType == "audio/wav" || mediaType == "audio/x-wav" || mediaType == "audio/wave"
	trimmedData := strings.TrimSpace(b64Data)
	// "RIFF" in base64 always starts with "UklGR".
	if !isWavMime && !strings.HasPrefix(trimmedData, "UklGR") {
		return "", "", false
	}
	if trimmedData == "" {
		return "", "", false
	}

	cleanB64 := trimmedData
	if strings.ContainsAny(cleanB64, " \t\r\n") {
		var sb strings.Builder
		sb.Grow(len(cleanB64))
		for i := 0; i < len(cleanB64); i++ {
			switch cleanB64[i] {
			case ' ', '\t', '\r', '\n':
			default:
				sb.WriteByte(cleanB64[i])
			}
		}
		cleanB64 = sb.String()
	}

	wav, err := base64.StdEncoding.DecodeString(cleanB64)
	if err != nil {
		wav, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleanB64, "="))
		if err != nil {
			return "", "", false
		}
	}

	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return "", "", false
	}

	var (
		foundFmt      bool
		foundData     bool
		audioFormat   uint16
		numChannels   uint16
		sampleRate    uint32
		bitsPerSample uint16
		pcmBytes      []byte
	)

	offset := 12
	for offset+8 <= len(wav) {
		chunkID := string(wav[offset : offset+4])
		chunkSize := int(uint64(binary.LittleEndian.Uint32(wav[offset+4 : offset+8])))
		dataStart := offset + 8
		if chunkSize < 0 || dataStart > len(wav) {
			break
		}
		dataEnd := dataStart + chunkSize
		if dataEnd > len(wav) {
			if chunkID == "data" && dataStart < len(wav) {
				dataEnd = len(wav)
			} else {
				break
			}
		}

		switch chunkID {
		case "fmt ":
			if dataEnd-dataStart < 16 {
				return "", "", false
			}
			fmtBuf := wav[dataStart:dataEnd]
			audioFormat = binary.LittleEndian.Uint16(fmtBuf[0:2])
			numChannels = binary.LittleEndian.Uint16(fmtBuf[2:4])
			sampleRate = binary.LittleEndian.Uint32(fmtBuf[4:8])
			bitsPerSample = binary.LittleEndian.Uint16(fmtBuf[14:16])
			// WAVE_FORMAT_EXTENSIBLE (0xFFFE) with Linear PCM SubFormat GUID prefix 0x0001.
			if audioFormat == 0xFFFE && len(fmtBuf) >= 40 && binary.LittleEndian.Uint16(fmtBuf[24:26]) == 1 {
				audioFormat = 1
			}
			foundFmt = true
		case "data":
			pcmBytes = wav[dataStart:dataEnd]
			foundData = true
		}

		if foundFmt && foundData {
			break
		}

		next := dataStart + chunkSize
		if chunkSize%2 == 1 {
			next++
		}
		if next <= offset {
			break
		}
		offset = next
	}

	if !foundFmt || !foundData {
		return "", "", false
	}
	if audioFormat != 1 || bitsPerSample != 16 {
		return "", "", false
	}
	if numChannels < 1 || numChannels > 8 || sampleRate < 8000 || sampleRate > 192000 {
		return "", "", false
	}

	frameBytes := int(numChannels) * 2
	alignedLen := len(pcmBytes) - (len(pcmBytes) % frameBytes)
	if alignedLen <= 0 {
		return "", "", false
	}
	pcmBytes = pcmBytes[:alignedLen]

	mimeOut := fmt.Sprintf("audio/L16;codec=pcm;rate=%d", sampleRate)
	if numChannels > 1 {
		mimeOut = fmt.Sprintf("audio/L16;codec=pcm;rate=%d;channels=%d", sampleRate, numChannels)
	}
	return base64.StdEncoding.EncodeToString(pcmBytes), mimeOut, true
}

// normalizeGeminiNativeTTSResponse normalizes non-standard reverse-proxy Gemini
// TTS responses into Google's official single-inlineData L16 PCM schema while
// preserving all top-level and candidate metadata fields.
func normalizeGeminiNativeTTSResponse(info *relaycommon.RelayInfo, responseBody []byte, geminiResponse *dto.GeminiChatResponse) []byte {
	if !isGeminiNativeAudioOnlyRequest(info) || geminiResponse == nil || len(geminiResponse.Candidates) == 0 {
		return responseBody
	}

	var patchedWireParts map[int][]map[string]any

	for ci := range geminiResponse.Candidates {
		parts := geminiResponse.Candidates[ci].Content.Parts
		if len(parts) == 0 {
			continue
		}

		hasAudioInline := false
		for _, p := range parts {
			if p.InlineData != nil && isGeminiAudioMimeType(p.InlineData.MimeType) && strings.TrimSpace(p.InlineData.Data) != "" {
				hasAudioInline = true
				break
			}
		}
		if !hasAudioInline {
			continue
		}

		candidateChanged := false
		cleanedParts := make([]dto.GeminiPart, 0, len(parts))
		wireParts := make([]map[string]any, 0, len(parts))

		for _, p := range parts {
			if p.InlineData == nil || !isGeminiAudioMimeType(p.InlineData.MimeType) || strings.TrimSpace(p.InlineData.Data) == "" {
				candidateChanged = true
				continue
			}
			mimeStr := p.InlineData.MimeType
			dataStr := p.InlineData.Data
			if pcmB64, pcmMime, ok := unwrapLinearPCMWav(mimeStr, dataStr); ok {
				mimeStr = pcmMime
				dataStr = pcmB64
				candidateChanged = true
			}
			cleanedParts = append(cleanedParts, dto.GeminiPart{
				InlineData: &dto.GeminiInlineData{
					MimeType: mimeStr,
					Data:     dataStr,
				},
			})
			wireParts = append(wireParts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": mimeStr,
					"data":     dataStr,
				},
			})
		}

		if candidateChanged && len(cleanedParts) > 0 {
			geminiResponse.Candidates[ci].Content.Parts = cleanedParts
			if patchedWireParts == nil {
				patchedWireParts = make(map[int][]map[string]any, len(geminiResponse.Candidates))
			}
			patchedWireParts[ci] = wireParts
		}
	}

	if len(patchedWireParts) == 0 {
		return responseBody
	}

	var rawRoot map[string]any
	if err := common.Unmarshal(responseBody, &rawRoot); err != nil {
		return responseBody
	}
	rawCandidates, ok := rawRoot["candidates"].([]any)
	if !ok {
		return responseBody
	}
	for ci, wireParts := range patchedWireParts {
		if ci < 0 || ci >= len(rawCandidates) {
			continue
		}
		candMap, ok := rawCandidates[ci].(map[string]any)
		if !ok {
			continue
		}
		contentMap, _ := candMap["content"].(map[string]any)
		if contentMap == nil {
			contentMap = map[string]any{"role": "model"}
			candMap["content"] = contentMap
		}
		contentMap["parts"] = wireParts
	}

	outBytes, err := common.Marshal(rawRoot)
	if err != nil {
		return responseBody
	}
	return outBytes
}
