package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

func runMarkdown(ctx context.Context, client *http.Client, concurrency int, input io.Reader, out io.Writer) (int, error) {
	source, err := io.ReadAll(input)
	if err != nil {
		return 2, fmt.Errorf("leer Markdown: %w", err)
	}

	document := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(source))
	var urls []string
	err = ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var destination []byte
		switch node := node.(type) {
		case *ast.Link:
			destination = util.URLEscape(node.Destination, true)
		case *ast.AutoLink:
			destination = util.URLEscape(node.URL(source), false)
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		}
		url := string(destination)
		scheme, _, hasScheme := strings.Cut(url, ":")
		if hasScheme && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")) {
			urls = append(urls, url)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return 2, fmt.Errorf("extraer enlaces Markdown: %w", err)
	}
	return checkLinks(ctx, client, concurrency, urls, out)
}
