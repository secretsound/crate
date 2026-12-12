package pipeline

import (
	"strings"
	"testing"
)

func TestHTMLTextKeepsReadableContentOnly(t *testing.T) {
	got := htmlText(`<html><head><title>My Page</title><style>p{color:red}</style><script>var x = "secret";</script></head>
		<body><h1>Heading</h1><p>First <b>bold</b> line.</p><script>alert(1)</script><ul><li>One</li><li>Two</li></ul></body></html>`)
	for _, want := range []string{"My Page", "Heading", "First bold line.", "One\nTwo"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	for _, bad := range []string{"color:red", "secret", "alert"} {
		if strings.Contains(got, bad) {
			t.Errorf("leaked %q in %q", bad, got)
		}
	}
}
