package frontmatter

import (
	"regexp"
	"strings"
)

// HasKey reports whether block -- the frontmatter Split returned -- has key
// at its top level with any value but "false": "key:" above an indented
// block, "key: true", "key: anything". It is how a note says what it is
// shown as, or what its text is: a markmap ("markmap:"), a D2 diagram
// ("d2:").
//
// Not asked of Parse, which declines a block it cannot display: a note is
// no less a map or a diagram for a YAML comment in its frontmatter. So it is
// a rule about lines. The key starts its line, which is what top level
// means; a key under another is indented, and a line that only mentions it
// starts with something else. A space has to follow the colon when a value
// does, as in YAML. A comment after the value is not the value.
func HasKey(block, key string) bool {
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `:(?:[ \t]+([^\r\n]*))?\r?$`)
	m := re.FindStringSubmatch(block)
	if m == nil {
		return false
	}
	value := m[1]
	if value == "#" || strings.HasPrefix(value, "# ") {
		value = ""
	} else if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}
	return strings.TrimSpace(value) != "false"
}
