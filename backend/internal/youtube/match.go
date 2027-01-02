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
		titleScore := titleMatchScore(normalizeMatchText(candidate.Title), titleTarget)
		artistScore := artistMatchScore(normalizeMatchText(candidate.Artist), artistTarget)
		if titleScore <= 0 {
			continue
		}
		if artistTarget != "" &&
			artistScore <= 0 &&
			!isGenericArtist(normalizeMatchText(candidate.Artist)) {
			continue
		}
		score := titleScore + artistScore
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
	case containsAsWords(candidate, target) || containsAsWords(target, candidate):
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
	case containsAsWords(candidate, target) || containsAsWords(target, candidate):
		return 20
	}
	if common := commonTokenCount(candidate, target); common > 0 {
		return 15
	}
	return 0
}

func containsAsWords(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	start := 0
	for start <= len(haystack)-len(needle) {
		index := strings.Index(haystack[start:], needle)
		if index < 0 {
			return false
		}
		position := start + index
		end := position + len(needle)
		leftBoundary := position == 0 || haystack[position-1] == ' '
		rightBoundary := end == len(haystack) || haystack[end] == ' '
		if leftBoundary && rightBoundary {
			return true
		}
		start = position + 1
	}
	return false
}

func isGenericArtist(value string) bool {
	switch value {
	case "unknown artist", "topic", "various artists", "va", "unknown":
		return true
	default:
		return false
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
