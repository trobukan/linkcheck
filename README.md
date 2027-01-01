# Linkcheck

[![Go CI](https://github.com/trobukan/linkcheck/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/trobukan/linkcheck/actions/workflows/ci.yml)

Linkcheck is a Go command-line tool that checks HTTP and HTTPS links from a text file before you publish documentation. It limits concurrent requests and prints results in input order.

## Quick start

Linux binaries for amd64 and arm64 are available on the [Releases page](https://github.com/trobukan/linkcheck/releases). Each release includes `checksums.txt` for SHA-256 verification.

Build from source with the Go version listed in [`go.mod`](go.mod).

```sh
git clone https://github.com/trobukan/linkcheck.git
cd linkcheck
go build -o linkcheck .
```

Put one full URL on each line of `urls.txt`. Blank lines are ignored.

```sh
printf '%s\n' 'https://example.com/' > urls.txt
./linkcheck --concurrency 4 --timeout 5s urls.txt
```

Pass options before the file name.

| Option | Default | What it controls |
| --- | --- | --- |
| `--concurrency N` | `4` | Maximum number of links checked at once. Use a positive integer. |
| `--timeout DURATION` | `5s` | Time limit for each link, including redirects. Use a positive duration such as `500ms` or `10s`. |

Linkcheck sends an HTTP `GET`, follows redirects, and reports the final status code or request error. Only a final `2xx` response passes. Press **Ctrl+C** to cancel active requests and skip pending links. The partial report keeps the original order and distinguishes canceled requests from links that were never checked.

| Exit code | Meaning |
| --- | --- |
| `0` | All links passed. |
| `1` | At least one link failed, including invalid URLs or request timeouts. |
| `2` | Invalid command usage or an unreadable or empty input list. |
| `130` | The batch was interrupted. |

## Local demo

```sh
go test -v -run '^TestDemo$' .
```

The test runs against a local HTTP server and strips its address from the printed report:

```text
200	/ok
404	/missing
200	/redirect
tiempo agotado	/slow
Total: 4 · Correctos: 2 · Fallidos: 2
```

The test passes because those two link failures are expected.

## Development

```sh
go vet ./...
go test -race ./...
go build ./...
```

## License

[MIT](LICENSE)
