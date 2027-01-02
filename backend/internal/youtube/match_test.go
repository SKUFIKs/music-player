package youtube

import "testing"

func TestSelectBestMatchRespectsDurationToleranceAndMetadata(t *testing.T) {
	candidates := []Track{
		{VideoID: "far00000001", Title: "Never Gonna Give You Up", Artist: "Rick Astley", DurationSec: 221},
		{VideoID: "cover000001", Title: "Never Gonna Give You Up", Artist: "Cover Band", DurationSec: 210},
		{VideoID: "right000001", Title: "Never Gonna Give You Up", Artist: "Rick Astley", DurationSec: 213},
		{VideoID: "close000001", Title: "Never Gonna Give You Up", Artist: "Rick Astley", DurationSec: 195},
	}

	match, ok := SelectBestMatch("Never Gonna Give You Up", "Rick Astley", 200, candidates)
	if !ok {
		t.Fatal("SelectBestMatch() did not find a match")
	}
	if match.VideoID != "close000001" {
		t.Fatalf("match = %s, want close000001", match.VideoID)
	}
}

func TestSelectBestMatchRejectsCandidatesOutsideDurationWindow(t *testing.T) {
	candidates := []Track{
		{VideoID: "short000001", Title: "Song", Artist: "Artist", DurationSec: 179},
		{VideoID: "long0000001", Title: "Song", Artist: "Artist", DurationSec: 221},
	}
	if match, ok := SelectBestMatch("Song", "Artist", 200, candidates); ok {
		t.Fatalf("SelectBestMatch() = %+v, want no match", match)
	}
}

func TestSelectBestMatchWithoutDurationUsesMetadata(t *testing.T) {
	candidates := []Track{
		{VideoID: "weak0000001", Title: "Other Song", Artist: "Someone"},
		{VideoID: "exact000001", Title: "Song", Artist: "Artist"},
	}
	match, ok := SelectBestMatch("Song", "Artist", 0, candidates)
	if !ok || match.VideoID != "exact000001" {
		t.Fatalf("SelectBestMatch() = (%+v, %v), want exact000001", match, ok)
	}
}

func TestSelectBestMatchHandlesFeatWithTitleVariants(t *testing.T) {
	candidates := []Track{
		{VideoID: "other000001", Title: "Disciples", Artist: "Tame Impala", DurationSec: 210},
		{VideoID: "drac0000001", Title: "Dracula (feat. JENNIE)", Artist: "Tame Impala", DurationSec: 210},
		{VideoID: "live0000001", Title: "Dracula (Live)", Artist: "Tame Impala", DurationSec: 211},
	}
	match, ok := SelectBestMatch("Dracula (with JENNIE)", "Tame Impala", 209, candidates)
	if !ok {
		t.Fatal("SelectBestMatch() did not find a match")
	}
	if match.VideoID != "drac0000001" {
		t.Fatalf("match = %s, want drac0000001", match.VideoID)
	}
}

func TestSelectBestMatchRejectsDifferentArtistAndWordSuffix(t *testing.T) {
	candidates := []Track{
		{VideoID: "cassetter01", Title: "Flashback", Artist: "Cassetter", DurationSec: 262},
	}
	if match, ok := SelectBestMatch("Flashbacks", "Craspore", 262, candidates); ok {
		t.Fatalf("SelectBestMatch() = %+v, want no match for a different artist", match)
	}
}

func TestSelectBestMatchIgnoresRadioEditWordOrder(t *testing.T) {
	candidates := []Track{
		{VideoID: "feder000001", Title: "Blind [Radio Edit] (feat. Emmi)", Artist: "Feder", DurationSec: 194},
	}
	match, ok := SelectBestMatch("Blind (feat. Emmi) (Radio Edit)", "Feder", 194, candidates)
	if !ok || match.VideoID != "feder000001" {
		t.Fatalf("SelectBestMatch() = (%+v, %v), want feder000001", match, ok)
	}
}
