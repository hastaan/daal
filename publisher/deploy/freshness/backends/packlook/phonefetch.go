package packlook

// THE PHONE'S FETCH, COPIED WORD FOR WORD (pack-seen design F1, F2).
//
// These are the request and response functions of core/bootstrap/fetcher.go.
// The publisher module may not import daal/core (cli_cell.go, invariant 33),
// so a copy is the only way to send exactly the bytes a phone sends and to
// read the answer exactly as a phone reads it. Go's own HTTP client would
// rewrite a path the phone sends as it is, and would call a file "seen" that
// no phone can get. TestTheCopyIsThePhonesFetch fails when a copy drifts
// from the phone's text. Edit the phone's file first, then copy again.
//
// The doc comments above the functions are not compared. The text of each
// function is, the comments inside it included.

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

const requestUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

func buildRequest(path, host string, port int) string {
	hostHeader := host
	if port != 443 {
		hostHeader = net.JoinHostPort(host, strconv.Itoa(port))
	}
	return fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nAccept: */*\r\nAccept-Encoding: identity\r\nConnection: close\r\n\r\n",
		path, hostHeader, requestUserAgent)
}

func splitHTTPSURL(u string) (host string, port int, path string, err error) {
	rest := strings.TrimPrefix(u, "https://")
	slash := strings.Index(rest, "/")
	hostPart := rest
	path = "/"
	if slash >= 0 {
		hostPart = rest[:slash]
		path = rest[slash:]
	}
	if i := strings.Index(hostPart, ":"); i >= 0 {
		host = hostPart[:i]
		port, err = strconv.Atoi(hostPart[i+1:])
		if err != nil {
			return "", 0, "", fmt.Errorf("fetcher: bad port: %w", err)
		}
	} else {
		host = hostPart
		port = 443
	}
	if host == "" {
		return "", 0, "", errors.New("fetcher: empty host")
	}
	return host, port, path, nil
}

func splitHTTPResponse(raw []byte) ([]byte, error) {
	idx := bytes.Index(raw, []byte("\r\n\r\n"))
	if idx < 0 {
		return nil, errors.New("fetcher: malformed HTTP response")
	}
	header := string(raw[:idx])
	body := raw[idx+4:]
	statusLine := strings.SplitN(header, "\r\n", 2)[0]
	parts := strings.SplitN(statusLine, " ", 3)
	if len(parts) < 3 {
		return nil, fmt.Errorf("fetcher: bad status line %q", statusLine)
	}
	if !strings.HasPrefix(parts[0], "HTTP/1.") {
		return nil, fmt.Errorf("fetcher: bad protocol %q", parts[0])
	}
	if parts[1] != "200" {
		return nil, fmt.Errorf("fetcher: non-200 status %s", parts[1])
	}
	// FRAMING. "Everything after the blank line is the body" is only
	// correct for an identity-encoded response with Connection: close,
	// which is what the bootstrap directory host happened to send. A
	// CDN-fronted object — and the freshness mirrors are explicitly
	// CDN-fronted static hosting — routinely answers with
	// `Transfer-Encoding: chunked`, and the old rule then returned a
	// body with hex chunk-size lines embedded in it. That fails JSON
	// parsing, and the caller reports the mirror as unreachable: a
	// working endpoint indistinguishable from a censored one, which is
	// the single worst way for this layer to fail.
	if isChunked(header) {
		return dechunk(body)
	}
	if n, ok := contentLength(header); ok && n >= 0 && n <= len(body) {
		return body[:n], nil
	}
	return body, nil
}

func headerValue(header, name string) (string, bool) {
	for _, line := range strings.Split(header, "\r\n")[1:] {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), name) {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func isChunked(header string) bool {
	v, ok := headerValue(header, "Transfer-Encoding")
	return ok && strings.Contains(strings.ToLower(v), "chunked")
}

func contentLength(header string) (int, bool) {
	v, ok := headerValue(header, "Content-Length")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, false
	}
	return n, true
}

func dechunk(body []byte) ([]byte, error) {
	const maxChunk = 8 << 20
	out := make([]byte, 0, len(body))
	for {
		idx := bytes.Index(body, []byte("\r\n"))
		if idx < 0 {
			return nil, errors.New("fetcher: truncated chunked response")
		}
		sizeLine := string(body[:idx])
		if semi := strings.IndexByte(sizeLine, ';'); semi >= 0 {
			sizeLine = sizeLine[:semi] // chunk extensions
		}
		size, err := strconv.ParseInt(strings.TrimSpace(sizeLine), 16, 64)
		if err != nil || size < 0 || size > maxChunk {
			return nil, fmt.Errorf("fetcher: bad chunk size %q", sizeLine)
		}
		body = body[idx+2:]
		if size == 0 {
			return out, nil
		}
		if int64(len(body)) < size+2 {
			return nil, errors.New("fetcher: truncated chunk")
		}
		out = append(out, body[:size]...)
		body = body[size+2:]
	}
}
