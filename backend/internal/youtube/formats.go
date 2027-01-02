package youtube

import "strings"

const (
	audioCodecOther = 0
	audioCodecOpus  = 1
	audioCodecM4A   = 2

	preferredBitrateMin = 96
	preferredBitrateMax = 192
)

// selectBestAudioFormat picks the best progressive audio stream from
// adaptiveFormats with a direct URL. AAC/M4A is preferred over Opus when both
// are available in the 96-192 kbps range. Opus remains the fallback.
func selectBestAudioFormat(formats []playerFormat) (playerFormat, bool) {
	bestIndex := -1
	bestTier := -1
	bestCodec := -1
	bestBitrate := -1
	for index, format := range formats {
		if !isDirectAudioFormat(format) {
			continue
		}
		codec := formatAudioCodecRank(format.MimeType)
		bitrate := format.Bitrate
		if bitrate <= 0 {
			bitrate = format.AverageBitrate
		}
		tier := formatBitrateTier(normalizeBitrateKbps(bitrate))
		if tier > bestTier ||
			(tier == bestTier && codec > bestCodec) ||
			(tier == bestTier && codec == bestCodec && bitrate > bestBitrate) {
			bestIndex = index
			bestTier = tier
			bestCodec = codec
			bestBitrate = bitrate
		}
	}
	if bestIndex < 0 {
		return playerFormat{}, false
	}
	return formats[bestIndex], true
}

// normalizeBitrateKbps converts InnerTube bitrates reported in bits per second
// (for example 142256) to kbps, while keeping already-normalized test values
// (for example 160) unchanged.
func normalizeBitrateKbps(bitrate int) int {
	if bitrate >= 10000 {
		return bitrate / 1000
	}
	return bitrate
}

func isDirectAudioFormat(format playerFormat) bool {
	if strings.TrimSpace(format.URL) == "" {
		return false
	}
	mime := strings.ToLower(strings.TrimSpace(format.MimeType))
	return strings.HasPrefix(mime, "audio/")
}

func formatAudioCodecRank(mimeType string) int {
	mime := strings.ToLower(mimeType)
	switch {
	case strings.Contains(mime, "mp4") || strings.Contains(mime, "m4a") || strings.Contains(mime, "aac"):
		return audioCodecM4A
	case strings.Contains(mime, "opus") || strings.Contains(mime, "webm"):
		return audioCodecOpus
	default:
		return audioCodecOther
	}
}

func formatBitrateTier(bitrate int) int {
	codecTier := 0
	if bitrate > 0 {
		codecTier = 1
	}
	if bitrate >= preferredBitrateMin && bitrate <= preferredBitrateMax {
		codecTier = 2
	}
	return codecTier
}
