package youtube

import "testing"

func TestSelectBestAudioFormatPrefersPreferredCodecAndBitrateRange(t *testing.T) {
	formats := []playerFormat{
		{Itag: 140, URL: "https://gv/m4a-128", MimeType: `audio/mp4; codecs="mp4a.40.2"`, Bitrate: 128},
		{Itag: 251, URL: "https://gv/opus-160", MimeType: `audio/webm; codecs="opus"`, Bitrate: 160},
		{Itag: 250, URL: "https://gv/opus-70", MimeType: `audio/webm; codecs="opus"`, Bitrate: 70},
		{Itag: 139, URL: "https://gv/m4a-48", MimeType: `audio/mp4; codecs="mp4a.40.5"`, Bitrate: 48},
		{Itag: 999, URL: "https://gv/other", MimeType: "audio/mpeg", Bitrate: 320},
	}
	selected, ok := selectBestAudioFormat(formats)
	if !ok {
		t.Fatal("selectBestAudioFormat() found no stream")
	}
	if selected.Itag != 251 {
		t.Fatalf("selected itag = %d, want 251 (opus 160)", selected.Itag)
	}
}

func TestSelectBestAudioFormatRejectsCipherOnlyAndNonAudio(t *testing.T) {
	formats := []playerFormat{
		{Itag: 140, MimeType: `audio/mp4; codecs="mp4a.40.2"`, Bitrate: 128},
		{Itag: 18, URL: "https://gv/video", MimeType: "video/mp4", Bitrate: 500},
	}
	if selected, ok := selectBestAudioFormat(formats); ok {
		t.Fatalf("selectBestAudioFormat() = %+v, want none", selected)
	}
}

func TestSelectBestAudioFormatNormalizesBitsPerSecondBitrates(t *testing.T) {
	formats := []playerFormat{
		{Itag: 139, URL: "https://gv/m4a-50", MimeType: "audio/mp4", Bitrate: 50600},
		{Itag: 140, URL: "https://gv/m4a-131", MimeType: "audio/mp4", Bitrate: 131121},
		{Itag: 251, URL: "https://gv/opus-142", MimeType: "audio/webm", Bitrate: 142256},
		{Itag: 999, URL: "https://gv/other-320", MimeType: "audio/mpeg", Bitrate: 320000},
	}
	selected, ok := selectBestAudioFormat(formats)
	if !ok {
		t.Fatal("selectBestAudioFormat() found no stream")
	}
	if selected.Itag != 251 {
		t.Fatalf("selected itag = %d, want 251 (opus ~142 kbps)", selected.Itag)
	}
	if got := normalizeBitrateKbps(142256); got != 142 {
		t.Fatalf("normalizeBitrateKbps(142256) = %d, want 142", got)
	}
}
