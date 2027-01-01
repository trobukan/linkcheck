package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMarkdown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/inline?a=1&b=2", "/reference", "/auto", "/bare":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	client.Transport = transport

	const base = "http://example.test"
	input := `[inline](BASE/inline?a=1&amp;b=2)
[reference][target]
<BASE/auto>
BASE/bare
[relative](README.md) [anchor](#example) [relative path](http)
[email](mailto:example@example.com) ![image](BASE/image.png)
` + "`BASE/inline-code`" + `

~~~sh
curl BASE/fenced-code
~~~

    curl BASE/indented-code

[broken](BASE/missing)

[target]: BASE/reference
[unused]: BASE/unused
`
	var output strings.Builder
	code, err := runMarkdown(t.Context(), client, 2,
		strings.NewReader(strings.ReplaceAll(input, "BASE", base)), &output)
	got := strings.ReplaceAll(output.String(), base, "")
	want := "200\t/inline?a=1&b=2\n200\t/reference\n200\t/auto\n200\t/bare\n" +
		"404\t/missing\nTotal: 5 · Correctos: 4 · Fallidos: 1\n"
	if code != 1 || err != nil || got != want {
		t.Fatalf("código: %d, error: %v, informe: %q; esperado: %q", code, err, got, want)
	}
}

func TestMarkdownWithoutHTTPLinks(t *testing.T) {
	var output strings.Builder
	code, err := runMarkdown(t.Context(), http.DefaultClient, 2,
		strings.NewReader("# Informe\n\n[sección](#informe)\n"), &output)
	if code != 0 || err != nil || output.String() != "Total: 0 · Correctos: 0 · Fallidos: 0\n" {
		t.Fatalf("código: %d, error: %v, informe: %q", code, err, output.String())
	}
}
