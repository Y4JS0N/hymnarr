package fetch

import (
	"strings"
	"testing"
)

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"AC/DC - Back": "AC_DC - Back", "../../etc/passwd": "_._.._etc_passwd", "...": "_", "Бумеранг": "Бумеранг", "What?": "What_",
	} {
		if got := FileName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if n := len(FileName(strings.Repeat("Ъ", 300))); n > 180 {
		t.Errorf("%d bytes", n)
	}
}
