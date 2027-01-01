package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDemo(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("/redirect", http.RedirectHandler("/ok", http.StatusFound))
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := server.Client()
	client.Timeout = 500 * time.Millisecond
	var input, output strings.Builder
	for _, path := range []string{"/ok", "/missing", "/redirect", "/slow"} {
		input.WriteString(server.URL + path + "\n")
	}
	code, err := run(t.Context(), client, strings.NewReader(input.String()), &output)
	got := strings.ReplaceAll(output.String(), server.URL, "")
	t.Logf("\n%s", got)
	want := "200\t/ok\n404\t/missing\n200\t/redirect\ntiempo agotado\t/slow\nTotal: 4 · Correctos: 2 · Fallidos: 2\n"
	if code != 1 || err != nil || got != want {
		t.Fatalf("código: %d, error: %v, informe: %q", code, err, got)
	}
}

func TestInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	for _, tc := range []struct {
		input string
		code  int
	}{
		{"\n", 2},
		{"url-invalida", 1},
		{strings.Repeat(server.URL+"\n", 10), 0},
	} {
		var output strings.Builder
		code, err := run(context.Background(), server.Client(), strings.NewReader(tc.input), &output)
		if code != tc.code || (err != nil) != (tc.code == 2) {
			t.Errorf("%q: código %d, error %v", tc.input, code, err)
		}
	}
}
