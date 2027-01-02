package container

import (
	"regexp"
	"strings"
)

const ansi = "[\u001B\u009B][[\\]()#;?]*(?:(?:(?:[a-zA-Z\\d]*(?:;[a-zA-Z\\d]*)*)?\u0007)|(?:(?:\\d{1,4}(?:;\\d{0,4})*)?[\\dA-PRZcf-ntqry=><~]))"

var re = regexp.MustCompile(ansi)

func StripANSI(str string) string {
	if !mayHaveANSI(str) {
		return str
	}
	return re.ReplaceAllString(str, "")
}

// IndexANSI returns the start and end of every sequence StripANSI removes.
func IndexANSI(str string) [][]int {
	if !mayHaveANSI(str) {
		return nil
	}
	return re.FindAllStringIndex(str, -1)
}

// mayHaveANSI keeps the regex off most lines. Every sequence starts with ESC or
// CSI, and almost no line has either.
func mayHaveANSI(str string) bool {
	return strings.IndexByte(str, 0x1B) >= 0 || strings.Contains(str, "\u009B")
}
