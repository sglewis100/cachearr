package release

import (
	"slices"
	"strings"
)

// tongues are the codes that files use for their sound tracks, as names and TMDB have them.
var tongues = map[string]string{
	"eng": "en", "spa": "es", "fre": "fr", "fra": "fr", "ger": "de", "deu": "de", "ita": "it", "por": "pt", "rus": "ru", "jpn": "ja", "kor": "ko", "chi": "zh", "zho": "zh", "cmn": "zh", "yue": "cn",
	"dut": "nl", "nld": "nl", "pol": "pl", "tur": "tr", "ukr": "uk", "hun": "hu", "cze": "cs", "ces": "cs", "slo": "sk", "slk": "sk", "swe": "sv", "dan": "da", "nor": "no", "nob": "no", "nno": "no", "fin": "fi",
	"ara": "ar", "tha": "th", "vie": "vi", "hin": "hi", "tam": "ta", "tel": "te", "mal": "ml", "kan": "kn", "ben": "bn", "mar": "mr", "gre": "el", "ell": "el", "heb": "he", "rum": "ro", "ron": "ro", "bul": "bg",
	"hrv": "hr", "srp": "sr", "slv": "sl", "cat": "ca", "baq": "eu", "eus": "eu", "glg": "gl", "ind": "id", "may": "ms", "msa": "ms", "per": "fa", "fas": "fa", "est": "et", "lav": "lv", "lit": "lt", "ice": "is", "isl": "is",
}

var tongueNames = map[string]string{"en": "English", "es": "Spanish", "fr": "French", "de": "German", "it": "Italian", "pt": "Portuguese", "ru": "Russian", "ja": "Japanese", "ko": "Korean", "zh": "Chinese", "cn": "Cantonese", "nl": "Dutch",
	"pl": "Polish", "tr": "Turkish", "uk": "Ukrainian", "hu": "Hungarian", "cs": "Czech", "sv": "Swedish", "da": "Danish", "no": "Norwegian", "fi": "Finnish", "hi": "Hindi", "ta": "Tamil", "te": "Telugu"}

// Unheard says what's wrong with the languages of a file's sound tracks, or nothing. One track that
// doesn't state its language, or has one that isn't known here, is given the benefit of the doubt.
func Unheard(tracks []string, original string, wanted []string) string {
	var names []string
	for _, t := range tracks {
		t = strings.ToLower(strings.TrimSpace(t))
		t, _, _ = strings.Cut(t, "-")
		code := tongues[t]
		if code == "" && len(t) == 2 {
			code = t
		}
		if code == "" || code == original || slices.Contains(wanted, code) || original == "" || code == "zh" && original == "cn" || code == "cn" && original == "zh" {
			return ""
		}
		n := tongueNames[code]
		if n == "" {
			n = "another language (" + code + ")"
		}
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "Its sound is only in " + strings.Join(names, " and ") + "."
}
