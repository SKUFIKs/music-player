package youtube

import (
	"math"
	"strings"
	"unicode"
)

const DurationToleranceSec = 20

// SelectBestMatch picks the best YouTube Music search result for a track.
// When targetDurationSec is positive, only candidates within ±20 seconds are
// eligible. Title/artist similarity ranks candidates, then duration distance.
func SelectBestMatch(
	targetTitle string,
	targetArtist string,
	targetDurationSec int,
	candidates []Track,
) (Track, bool) {
	titleTarget := normalizeMatchText(targetTitle)
	artistTarget := normalizeMatchText(targetArtist)

	bestIndex := -1
	bestScore := -1
	bestDistance := math.MaxInt
	for index, candidate := range candidates {
		if candidate.VideoID == "" {
			continue
		}
		distance := 0
		if targetDurationSec > 0 {
			if candidate.DurationSec <= 0 {
				continue
			}
			distance = absInt(candidate.DurationSec - targetDurationSec)
			if distance > DurationToleranceSec {
				continue
			}
		}
		score := titleMatchScore(normalizeMatchText(candidate.Title), titleTarget) +
			artistMatchScore(normalizeMatchText(candidate.Artist), artistTarget)
		if score <= 0 {
			continue
		}
		if score > bestScore || (score == bestScore && distance < bestDistance) {
			bestIndex = index
			bestScore = score
			bestDistance = distance
		}
	}
	if bestIndex < 0 {
		return Track{}, false
	}
	return candidates[bestIndex], true
}

func normalizeMatchText(value string) string {
	var builder strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			builder.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			builder.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(builder.String())
}

func titleMatchScore(candidate, target string) int {
	switch {
	case candidate == "" || target == "":
		return 0
	case candidate == target:
		return 100
	case strings.Contains(candidate, target) || strings.Contains(target, candidate):
		return 50
	}
	common := commonTokenCount(candidate, target)
	if common > 0 {
		score := 30 + common*10
		if score > 45 {
			score = 45
		}
		return score
	}
	return 0
}

func artistMatchScore(candidate, target string) int {
	switch {
	case candidate == "" || target == "":
		return 0
	case candidate == target:
		return 40
	case strings.Contains(candidate, target) || strings.Contains(target, candidate):
		return 20
	default:
		return 0
	}
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func commonTokenCount(left, right string) int {
	leftTokens := strings.Fields(left)
	if len(leftTokens) == 0 {
		return 0
	}
	rightSet := make(map[string]struct{})
	for _, token := range strings.Fields(right) {
		if len(token) > 0 {
			rightSet[token] = struct{}{}
		}
	}
	count := 0
	seen := make(map[string]struct{})
	for _, token := range leftTokens {
		if len(token) == 0 {
			continue
		}
		if _, duplicate := seen[token]; duplicate {
			continue
		}
		seen[token] = struct{}{}
		if _, ok := rightSet[token]; ok {
			count++
		}
	}
	return count
}
