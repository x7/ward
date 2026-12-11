package vault

import (
	"crypto/rand"
	_ "embed"
	"math"
	"math/big"
	"strings"
	"unicode"
)

//go:embed words/eff.txt
var wordData string

var wordList = strings.Fields(wordData)

const (
	lowerSet     = "abcdefghijklmnopqrstuvwxyz"
	upperSet     = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digitSet     = "0123456789"
	symbolSet    = "!@#$%^&*-_=+?.,:;~"
	ambiguousSet = "Il1O0o|`'\""
)

type GenOptions struct {
	Words     bool
	Length    int
	Upper     bool
	Digits    bool
	Symbols   bool
	Ambiguous bool
	WordCount int
	Separator string
	Capital   bool
	WordDigit bool
}

func DefaultGen() GenOptions {
	return GenOptions{
		Length:    20,
		Upper:     true,
		Digits:    true,
		Symbols:   true,
		WordCount: 5,
		Separator: "-",
		Capital:   true,
		WordDigit: true,
	}
}

func randInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}

	return int(v.Int64())
}

func Generate(o GenOptions) string {
	if o.Words {
		return generateWords(o)
	}

	return generateChars(o)
}

func generateChars(o GenOptions) string {
	sets := []string{lowerSet}
	if o.Upper {
		sets = append(sets, upperSet)
	}

	if o.Digits {
		sets = append(sets, digitSet)
	}

	if o.Symbols {
		sets = append(sets, symbolSet)
	}

	for i, s := range sets {
		sets[i] = dropAmbiguous(s, o.Ambiguous)
	}

	length := max(o.Length, len(sets))
	all := strings.Join(sets, "")
	out := make([]byte, length)

	for i := range out {
		out[i] = all[randInt(len(all))]
	}

	pos := randomPositions(length, len(sets))
	for i, s := range sets {
		out[pos[i]] = s[randInt(len(s))]
	}

	return string(out)
}

func dropAmbiguous(set string, keep bool) string {
	if keep {
		return set
	}

	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(ambiguousSet, r) {
			return -1
		}

		return r
	}, set)
}

func randomPositions(n, k int) []int {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}

	for i := n - 1; i > 0; i-- {
		j := randInt(i + 1)
		idx[i], idx[j] = idx[j], idx[i]
	}

	return idx[:k]
}

func generateWords(o GenOptions) string {
	count := max(o.WordCount, 3)
	words := make([]string, count)
	for i := range words {
		words[i] = wordList[randInt(len(wordList))]
	}

	if o.Capital {
		i := randInt(count)
		words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
	}

	if o.WordDigit {
		i := randInt(count)
		words[i] += string(digitSet[randInt(10)])
	}

	return strings.Join(words, o.Separator)
}

func (o GenOptions) Bits() float64 {
	if o.Words {
		bits := float64(max(o.WordCount, 3)) * math.Log2(float64(len(wordList)))
		if o.WordDigit {
			bits += math.Log2(10)
		}

		return bits
	}

	size := len(dropAmbiguous(lowerSet, o.Ambiguous))
	opts := []struct {
		on  bool
		set string
	}{{o.Upper, upperSet}, {o.Digits, digitSet}, {o.Symbols, symbolSet}}

	for _, x := range opts {
		if x.on {
			size += len(dropAmbiguous(x.set, o.Ambiguous))
		}
	}

	return float64(o.Length) * math.Log2(float64(size))
}

type Strength int

const (
	StrengthNone Strength = iota
	StrengthWeak
	StrengthFair
	StrengthGood
	StrengthStrong
)

var strengthNames = []string{"", "Weak", "Fair", "Good", "Strong"}

func (s Strength) String() string {
	return strengthNames[s]
}

func StrengthOfBits(bits float64) Strength {
	switch {
	case bits < 40:
		return StrengthWeak
	case bits < 60:
		return StrengthFair
	case bits < 80:
		return StrengthGood
	}

	return StrengthStrong
}

func EstimateBits(pw string) float64 {
	if pw == "" {
		return 0
	}

	if isCommon(pw) {
		return 8
	}

	pool := 0
	classes := []struct {
		test func(rune) bool
		size int
	}{
		{unicode.IsLower, 26}, {unicode.IsUpper, 26}, {unicode.IsDigit, 10},
		{func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }, 33},
	}

	for _, c := range classes {
		if strings.IndexFunc(pw, c.test) >= 0 {
			pool += c.size
		}
	}

	runes := []rune(pw)
	effective := float64(len(runes)) - patternPenalty(runes)
	if pool == 0 || effective < 1 {
		return 1
	}

	return effective * math.Log2(float64(pool))
}

func patternPenalty(r []rune) float64 {
	pen := 0.0
	for i := 1; i < len(r); i++ {
		d := r[i] - r[i-1]
		if d == 0 || d == 1 || d == -1 {
			pen += 0.6
		}
	}

	low := strings.ToLower(string(r))
	for _, w := range commonParts {
		if strings.Contains(low, w) {
			pen += float64(len(w)) * 0.75
		}
	}

	return pen
}

func isCommon(pw string) bool {
	low := strings.ToLower(pw)
	for _, c := range commonPasswords {
		if low == c {
			return true
		}
	}

	return false
}

func PasswordStrength(pw string) Strength {
	if pw == "" {
		return StrengthNone
	}

	return StrengthOfBits(EstimateBits(pw))
}

var commonParts = []string{"password", "passw0rd", "qwerty", "asdf", "letmein", "admin", "welcome", "monkey", "dragon", "iloveyou", "abc123", "1234", "0000", "1111"}

var commonPasswords = []string{
	"123456", "123456789", "12345678", "password", "qwerty123", "qwerty", "1q2w3e", "111111",
	"123123", "abc123", "password1", "1234567", "12345", "1234567890", "000000", "iloveyou",
	"admin", "welcome", "monkey", "dragon", "letmein", "football", "baseball", "sunshine",
	"princess", "trustno1", "superman", "starwars", "hello123", "qwertyuiop",
}
