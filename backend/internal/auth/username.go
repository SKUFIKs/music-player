package auth

import (
	"strings"
	"unicode"
)

// NormalizeUsernameForLookup removes invisible formatting characters and maps
// common Cyrillic/Greek lookalikes to their ASCII equivalents for a fallback
// login lookup. The exact username lookup is always attempted first.
func NormalizeUsernameForLookup(raw string) string {
	trimmed := strings.TrimSpace(raw)
	var builder strings.Builder
	builder.Grow(len(trimmed))
	for _, r := range trimmed {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cc, r) {
			continue
		}
		builder.WriteRune(usernameConfusableASCII(r))
	}
	return builder.String()
}

func usernameConfusableASCII(r rune) rune {
	switch r {
	case '\u0410': // А
		return 'A'
	case '\u0430': // а
		return 'a'
	case '\u0421': // С
		return 'C'
	case '\u0441': // с
		return 'c'
	case '\u0415': // Е
		return 'E'
	case '\u0435': // е
		return 'e'
	case '\u041a': // К
		return 'K'
	case '\u043a': // к
		return 'k'
	case '\u041c': // М
		return 'M'
	case '\u043c': // м
		return 'm'
	case '\u041d': // Н
		return 'H'
	case '\u043d': // н
		return 'h'
	case '\u041e': // О
		return 'O'
	case '\u043e': // о
		return 'o'
	case '\u0420': // Р
		return 'P'
	case '\u0440': // р
		return 'p'
	case '\u0422': // Т
		return 'T'
	case '\u0442': // т
		return 't'
	case '\u0423': // У
		return 'Y'
	case '\u0443': // у
		return 'y'
	case '\u0425': // Х
		return 'X'
	case '\u0445': // х
		return 'x'
	case '\u0406': // І
		return 'I'
	case '\u0456': // і
		return 'i'
	case '\u0408': // Ј
		return 'J'
	case '\u0458': // ј
		return 'j'
	case '\u0391': // Α
		return 'A'
	case '\u03b1': // α
		return 'a'
	case '\u0395': // Ε
		return 'E'
	case '\u03b5': // ε
		return 'e'
	case '\u039a': // Κ
		return 'K'
	case '\u03ba': // κ
		return 'k'
	case '\u039c': // Μ
		return 'M'
	case '\u03bc': // μ
		return 'm'
	case '\u039d': // Ν
		return 'N'
	case '\u03bd': // ν
		return 'v'
	case '\u039f': // Ο
		return 'O'
	case '\u03bf': // ο
		return 'o'
	case '\u03a1': // Ρ
		return 'P'
	case '\u03c1': // ρ
		return 'p'
	case '\u03a4': // Τ
		return 'T'
	case '\u03c4': // τ
		return 't'
	case '\u03a7': // Χ
		return 'X'
	case '\u03c7': // χ
		return 'x'
	case '\u0399': // Ι
		return 'I'
	case '\u03b9': // ι
		return 'i'
	default:
		return r
	}
}
