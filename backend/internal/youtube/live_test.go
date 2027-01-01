package youtube

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

func TestLiveResolveAndRange(t *testing.T) {
	if os.Getenv("RUN_LIVE_YOUTUBE_TEST") != "1" {
		t.Skip("RUN_LIVE_YOUTUBE_TEST is not set; skipping live YouTube test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	client, err := NewClient(Config{})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	tracks, err := client.Search(ctx, "Tame Impala Dracula (with JENNIE)")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(tracks) == 0 {
		t.Fatal("Search() returned no tracks")
	}
	match, ok := SelectBestMatch("Dracula (with JENNIE)", "Tame Impala", 209, tracks)
	if !ok {
		t.Fatalf("SelectBestMatch() found no match in %+v", tracks)
	}
	t.Logf("search match video_id=%s title=%q artist=%q duration=%d", match.VideoID, match.Title, match.Artist, match.DurationSec)

	stream, err := client.ResolveAudioStream(ctx, match.VideoID)
	if err != nil {
		t.Fatalf("ResolveAudioStream() error = %v", err)
	}
	if stream.URL == "" || stream.MimeType == "" {
		t.Fatalf("unexpected stream: %+v", stream)
	}
	// ExoPlayer sends no Range on its initial request; the relay must rewrite it
	// to a bounded googlevideo Range and still return 206 with Content-Range.
	resp, err := client.OpenAudioStream(ctx, match.VideoID, "")
	if err != nil {
		t.Fatalf("OpenAudioStream() error = %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read stream body: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("stream body is empty")
	}
	t.Logf(
		"resolved itag=%d mime=%s bitrate=%d; range status=%d bytes=%d contentRange=%q",
		stream.Itag,
		stream.MimeType,
		stream.Bitrate,
		resp.StatusCode,
		len(body),
		resp.ContentRange,
	)
}
