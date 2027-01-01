package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
	code, err := run(t.Context(), client, defaultConcurrency, strings.NewReader(input.String()), &output)
	got := strings.ReplaceAll(output.String(), server.URL, "")
	t.Logf("\n%s", got)
	want := "200\t/ok\n404\t/missing\n200\t/redirect\ntiempo agotado\t/slow\nTotal: 4 · Correctos: 2 · Fallidos: 2\n"
	if code != 1 || err != nil || got != want {
		t.Fatalf("código: %d, error: %v, informe: %q", code, err, got)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	t.Run("predeterminado", func(t *testing.T) {
		checkConcurrencyLimit(t, defaultConcurrency)
	})
	t.Run("configurado", func(t *testing.T) {
		checkConcurrencyLimit(t, 2)
	})
}

func checkConcurrencyLimit(t *testing.T, limit int) {
	t.Helper()
	total := limit + 1

	type request struct {
		path    string
		active  int
		release chan struct{}
	}
	started := make(chan request, total)
	releaseAll := make(chan struct{})
	var active atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := request{r.URL.Path, int(active.Add(1)), make(chan struct{})}
		started <- current
		select {
		case <-current.release:
		case <-releaseAll:
		case <-r.Context().Done():
		}
		active.Add(-1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var input, output, want strings.Builder
	for i := range total {
		url := fmt.Sprintf("%s/%d", server.URL, i)
		fmt.Fprintln(&input, url)
		fmt.Fprintf(&want, "200\t%s\n", url)
	}
	fmt.Fprintf(&want, "Total: %d · Correctos: %d · Fallidos: 0\n", total, total)

	done := make(chan error, 1)
	go func() {
		code, err := run(ctx, server.Client(), limit, strings.NewReader(input.String()), &output)
		if code != 0 || err != nil {
			done <- fmt.Errorf("código: %d, error: %v", code, err)
			return
		}
		done <- nil
	}()

	nextRequest := func() request {
		t.Helper()
		select {
		case current := <-started:
			return current
		case <-ctx.Done():
			t.Fatal("no llegó la petición esperada")
			return request{}
		}
	}

	peak := 0
	var release chan struct{}
	for range limit {
		current := nextRequest()
		peak = max(peak, current.active)
		if current.path != "/0" {
			release = current.release
		}
	}
	if peak != limit {
		t.Fatalf("máximo inicial: %d; esperado: %d", peak, limit)
	}
	select {
	case current := <-started:
		t.Fatalf("la petición %s comenzó antes de liberar un trabajador", current.path)
	case <-time.After(50 * time.Millisecond):
	}

	// Dejar /0 bloqueada para que las respuestas terminen en otro orden.
	close(release)
	last := nextRequest()
	if last.path != fmt.Sprintf("/%d", total-1) || last.active > limit {
		t.Fatalf("última petición: %s; peticiones activas: %d", last.path, last.active)
	}
	close(releaseAll)

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		if got := output.String(); got != want.String() {
			t.Fatalf("informe: %q; esperado: %q", got, want.String())
		}
	case <-ctx.Done():
		t.Fatal("la comprobación no terminó")
	}
}

func TestCancelBatch(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	var pendingRequests atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(canceled)
	})
	mux.HandleFunc("/pending", func(w http.ResponseWriter, r *http.Request) {
		pendingRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	guard, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(guard)
	defer cancel()
	input := fmt.Sprintf("%[1]s/ok\n%[1]s/slow\n%[1]s/pending\n", server.URL)
	type outcome struct {
		code   int
		err    error
		report string
	}
	done := make(chan outcome, 1)
	go func() {
		var output strings.Builder
		code, err := run(ctx, server.Client(), 1, strings.NewReader(input), &output)
		done <- outcome{code, err, strings.ReplaceAll(output.String(), server.URL, "")}
	}()

	select {
	case <-started:
		cancel()
	case <-guard.Done():
		t.Fatal("no comenzó la petición lenta")
	}
	select {
	case <-canceled:
	case <-guard.Done():
		t.Fatal("el servidor no detectó la cancelación")
	}
	select {
	case got := <-done:
		want := "200\t/ok\ncancelado\t/slow\nsin comprobar\t/pending\n" +
			"Total: 3 · Correctos: 1 · Fallidos: 0 · Cancelados: 1 · Sin comprobar: 1\n"
		if got.code != 130 || !errors.Is(got.err, context.Canceled) || got.report != want {
			t.Fatalf("código: %d, error: %v, informe: %q", got.code, got.err, got.report)
		}
	case <-guard.Done():
		t.Fatal("el lote no terminó tras cancelar")
	}
	if got := pendingRequests.Load(); got != 0 {
		t.Fatalf("el servidor recibió %d peticiones pendientes", got)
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
		code, err := run(context.Background(), server.Client(), defaultConcurrency, strings.NewReader(tc.input), &output)
		if code != tc.code || (err != nil) != (tc.code == 2) {
			t.Errorf("%q: código %d, error %v", tc.input, code, err)
		}
	}
}
