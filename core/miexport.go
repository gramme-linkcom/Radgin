package core

// MIRecord is one line of GDB/MI output (exported for the general mode's
// C/C++ debugger).
type MIRecord struct {
	Token   int
	HasTok  bool
	Kind    byte // '^' result, '*' exec async, '=' notify, '~' console, '@' target, '&' log
	Class   string
	Results map[string]any
	Text    string
}

func ParseMI(line string) (MIRecord, bool) {
	r, ok := parseMILine(line)
	return MIRecord{Token: r.token, HasTok: r.hasTok, Kind: r.kind, Class: r.class, Results: r.results, Text: r.text}, ok
}

func MIStr(m map[string]any, k string) string { return miStr(m, k) }

func MIQuote(s string) string { return miQuote(s) }
