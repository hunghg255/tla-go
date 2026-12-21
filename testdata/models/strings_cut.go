// want: invariant NeverC
// tlc: skip (string functions are not translated to TLA+)
package m

import "strings"

var key, value string
var n int

//tla:values s "a=b", "ab", "=", "b=a=c"
func Parse(s string) {
	k, v, ok := strings.Cut(s, "=")
	if ok {
		key, value = k, v
	}
	n = strings.LastIndex(s, "=") + strings.IndexByte(s, 'b') + strings.LastIndexByte(s, 'a') + strings.Compare(s, "b")
	if strings.ContainsRune(s, 'c') && strings.ContainsAny(s, "xc") {
		n = 100
	}
}

func NeverC() bool { return n != 100 }
