package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
)

const defaultConcurrency = 4

type result struct {
	status int
	err    error
}

func check(ctx context.Context, client *http.Client, url string) result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return result{err: err}
	}
	resp, err := client.Do(req)
	if err != nil {
		return result{err: err}
	}
	resp.Body.Close()
	return result{status: resp.StatusCode}
}

func run(ctx context.Context, client *http.Client, concurrency int, input io.Reader, out io.Writer) (int, error) {
	var urls []string
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		if url := strings.TrimSpace(scanner.Text()); url != "" {
			urls = append(urls, url)
		}
	}
	if err := scanner.Err(); err != nil {
		return 2, fmt.Errorf("leer enlaces: %w", err)
	}
	if len(urls) == 0 {
		return 2, errors.New("la lista de enlaces está vacía")
	}

	return checkLinks(ctx, client, concurrency, urls, out)
}

func checkLinks(ctx context.Context, client *http.Client, concurrency int, urls []string, out io.Writer) (int, error) {
	results := make([]result, len(urls))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(concurrency, len(urls)) {
		workers.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				results[i] = check(ctx, client, urls[i])
			}
		})
	}
dispatch:
	for i := range urls {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	workers.Wait()

	interrupted := ctx.Err()
	var passed, failed, canceled, pending int
	for i, r := range results {
		label := fmt.Sprint(r.status)
		switch {
		case r.status == 0 && r.err == nil:
			label = "sin comprobar"
			pending++
		case interrupted != nil && errors.Is(r.err, context.Canceled):
			label = "cancelado"
			canceled++
		case errors.Is(r.err, context.DeadlineExceeded):
			label = "tiempo agotado"
			failed++
		case r.err != nil:
			label = r.err.Error()
			failed++
		case r.status >= 200 && r.status < 300:
			passed++
		default:
			failed++
		}
		fmt.Fprintf(out, "%s\t%s\n", label, urls[i])
	}
	fmt.Fprintf(out, "Total: %d · Correctos: %d · Fallidos: %d", len(urls), passed, failed)
	if interrupted != nil {
		fmt.Fprintf(out, " · Cancelados: %d · Sin comprobar: %d\n", canceled, pending)
		return 130, fmt.Errorf("comprobación interrumpida: %w", interrupted)
	}
	fmt.Fprintln(out)
	if failed > 0 {
		return 1, nil
	}
	return 0, nil
}

func main() {
	concurrency := flag.Int("concurrency", defaultConcurrency, "máximo de peticiones simultáneas")
	timeout := flag.Duration("timeout", 5*time.Second, "tiempo máximo por enlace")
	markdown := flag.Bool("markdown", false, "extraer enlaces de un archivo Markdown")
	flag.Parse()
	if *concurrency <= 0 {
		fmt.Fprintln(os.Stderr, "concurrency debe ser un entero positivo")
		os.Exit(2)
	}
	if flag.NArg() != 1 || *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "uso: linkcheck [--concurrency 4] [--timeout 5s] [--markdown] archivo")
		os.Exit(2)
	}
	file, err := os.Open(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	runInput := run
	if *markdown {
		runInput = runMarkdown
	}
	code, err := runInput(ctx, &http.Client{Timeout: *timeout}, *concurrency, file, os.Stdout)
	stop()
	file.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}
