# WireVeil

WireVeil is a fast, lightweight, keyboard-driven terminal MITM HTTP/HTTPS proxy written in Go. It is a minimalist alternative to Burp Suite and mitmproxy for developers who prefer the terminal.

## Features

- On-the-fly TLS interception with a local root CA and a thread-safe LRU leaf certificate cache.
- Captures full HTTP and HTTPS transactions: method, URL, status, duration, headers, and bodies up to 2 MB.
- Interactive TUI with live traffic list, request/response inspector, filtering, and scrolling.
- Live intercept mode to pause, forward, or drop requests.
- Request replay and response diff.
- HAR 1.2 export for browser DevTools and HAR analyzers.
- Headless mode for scripts and CI.
- Pure Go build with no CGO.

## HAR Export

Exported `.har` files can be analyzed directly in [TraceLens](https://github.com/syntaxxsl/tracelens) ([live demo](https://syntaxxsl.github.io/tracelens/)).

## Architecture

```
+-----------+        +----------------+        +------------------+
|  Browser  | -----> |  WireVeil      | -----> |  Upstream Server |
|  / Client | <----- |  MITM Proxy    | <----- |                  |
+-----------+        +----------------+        +------------------+
                            |   |
                            v   v
                     +-------------+
                     |  In-memory  |
                     |  Ring Store |
                     +-------------+
                            |
                            v
                     +-------------+
                     |  TUI / HAR  |
                     +-------------+
```

The proxy core runs an HTTP server that handles plain HTTP and HTTPS CONNECT tunneling. For HTTPS, it performs a TLS handshake with the client using a leaf certificate signed by the local root CA, then forwards the request over TLS to the upstream server. Captured transactions are stored in a thread-safe ring buffer and broadcast on a channel for the TUI.

## Keybindings

| Key | Action |
| --- | --- |
| j / k | Move selection up and down |
| / | Filter by host, path, method, or status |
| Tab | Switch inspector tab (Request / Response) |
| i | Toggle intercept mode |
| f | Forward paused request |
| d | Drop paused request |
| m | Mark transaction as diff base |
| v | Open response diff view |
| e | Export captured traffic to HAR |
| r | Replay selected request |
| c | Clear captured transactions |
| q / Ctrl+C | Quit |

## Trusting the CA

WireVeil generates a root CA on first run. Add `ca.crt` to your system or tool trust store.

macOS:

```
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.wireveil/ca.crt
```

Linux (Debian/Ubuntu):

```
sudo cp ~/.wireveil/ca.crt /usr/local/share/ca-certificates/wireveil.crt
sudo update-ca-certificates
```

curl:

```
curl --cacert ~/.wireveil/ca.crt -x http://127.0.0.1:8080 https://example.com
```

## Build and Run

Build:

```
go build ./cmd/wireveil
```

Run with TUI (default):

```
./wireveil --addr :8080 --ca-dir ~/.wireveil
```

Run headless:

```
./wireveil --addr :8080 --ca-dir ~/.wireveil --headless
```

Flags:

- `--addr`: listen address (default `:8080`).
- `--ca-dir`: directory for the root CA (default `~/.wireveil`).
- `--verbose`: verbose logging.
- `--headless`: run without the TUI.

## Tests

```
go test -race ./...
go vet ./...
```