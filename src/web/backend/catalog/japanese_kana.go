package catalog

import (
	"strings"
	"unicode"
)

// kanaRomanizedVariants returns conservative Hepburn-like romanisations for
// hiragana and katakana text. It deliberately leaves kanji untouched: without
// a dictionary, guessing kanji readings would create unsafe duplicate matches.
func kanaRomanizedVariants(value string) []string {
	var roman strings.Builder
	runes := []rune(strings.ToLower(value))
	lastVowel := byte(0)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == 'ー' {
			if lastVowel != 0 {
				roman.WriteByte(lastVowel)
			}
			continue
		}
		if r == 'っ' || r == 'ッ' {
			if i+1 < len(runes) {
				next := kanaSyllable(runes[i+1])
				if len(next) > 0 && !strings.ContainsRune("aeiou", rune(next[0])) {
					roman.WriteByte(next[0])
				}
			}
			continue
		}
		if i+1 < len(runes) {
			pair := []rune{toHiragana(runes[i]), toHiragana(runes[i+1])}
			if combined, ok := kanaDigraph[string(pair)]; ok {
				roman.WriteString(combined)
				lastVowel = finalVowel(combined, lastVowel)
				i++
				continue
			}
		}
		syllable := kanaSyllable(r)
		if syllable == "" {
			roman.WriteRune(r)
			if unicode.IsLetter(r) {
				lastVowel = 0
			}
			continue
		}
		roman.WriteString(syllable)
		lastVowel = finalVowel(syllable, lastVowel)
	}
	full := normalizeName(roman.String())
	if full == "" || full == normalizeName(value) {
		return nil
	}
	// Japanese long vowels are commonly written both with a macron/extra
	// vowel and with a single vowel in music titles (e.g. けっかおーらい:
	// kekkaōrai / kekkaorai). Keep both forms as comparison-only aliases.
	collapsed := collapseRepeatedVowels(full)
	if collapsed != full {
		return []string{full, collapsed}
	}
	return []string{full}
}

func kanaTextSegments(value string) []string {
	segments := make([]string, 0)
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			segments = append(segments, current.String())
			current.Reset()
		}
	}
	for _, r := range value {
		isKana := (r >= 0x3040 && r <= 0x309f) || (r >= 0x30a0 && r <= 0x30ff)
		if isKana {
			current.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return segments
}

func finalVowel(value string, fallback byte) byte {
	for i := len(value) - 1; i >= 0; i-- {
		if strings.ContainsRune("aeiou", rune(value[i])) {
			return value[i]
		}
	}
	return fallback
}

func collapseRepeatedVowels(value string) string {
	var out strings.Builder
	var previous rune
	for _, r := range value {
		if strings.ContainsRune("aeiou", r) && r == previous {
			continue
		}
		out.WriteRune(r)
		previous = r
	}
	return out.String()
}

func toHiragana(r rune) rune {
	if r >= 'ァ' && r <= 'ヶ' {
		return r - 0x60
	}
	return r
}

func kanaSyllable(r rune) string {
	return kanaBasic[toHiragana(r)]
}

var kanaBasic = map[rune]string{
	'あ':"a",'い':"i",'う':"u",'え':"e",'お':"o",
	'か':"ka",'き':"ki",'く':"ku",'け':"ke",'こ':"ko",
	'さ':"sa",'し':"shi",'す':"su",'せ':"se",'そ':"so",
	'た':"ta",'ち':"chi",'つ':"tsu",'て':"te",'と':"to",
	'な':"na",'に':"ni",'ぬ':"nu",'ね':"ne",'の':"no",
	'は':"ha",'ひ':"hi",'ふ':"fu",'へ':"he",'ほ':"ho",
	'ま':"ma",'み':"mi",'む':"mu",'め':"me",'も':"mo",
	'や':"ya",'ゆ':"yu",'よ':"yo",
	'ら':"ra",'り':"ri",'る':"ru",'れ':"re",'ろ':"ro",
	'わ':"wa",'を':"o",'ん':"n",
	'が':"ga",'ぎ':"gi",'ぐ':"gu",'げ':"ge",'ご':"go",
	'ざ':"za",'じ':"ji",'ず':"zu",'ぜ':"ze",'ぞ':"zo",
	'だ':"da",'ぢ':"ji",'づ':"zu",'で':"de",'ど':"do",
	'ば':"ba",'び':"bi",'ぶ':"bu",'べ':"be",'ぼ':"bo",
	'ぱ':"pa",'ぴ':"pi",'ぷ':"pu",'ぺ':"pe",'ぽ':"po",
	'ぁ':"a",'ぃ':"i",'ぅ':"u",'ぇ':"e",'ぉ':"o",
	'ゃ':"ya",'ゅ':"yu",'ょ':"yo",'ゔ':"vu",
}

var kanaDigraph = map[string]string{
	"きゃ":"kya","きゅ":"kyu","きょ":"kyo",
	"しゃ":"sha","しゅ":"shu","しょ":"sho",
	"ちゃ":"cha","ちゅ":"chu","ちょ":"cho",
	"にゃ":"nya","にゅ":"nyu","にょ":"nyo",
	"ひゃ":"hya","ひゅ":"hyu","ひょ":"hyo",
	"みゃ":"mya","みゅ":"myu","みょ":"myo",
	"りゃ":"rya","りゅ":"ryu","りょ":"ryo",
	"ぎゃ":"gya","ぎゅ":"gyu","ぎょ":"gyo",
	"じゃ":"ja","じゅ":"ju","じょ":"jo",
	"ぢゃ":"ja","ぢゅ":"ju","ぢょ":"jo",
	"びゃ":"bya","びゅ":"byu","びょ":"byo",
	"ぴゃ":"pya","ぴゅ":"pyu","ぴょ":"pyo",
}
