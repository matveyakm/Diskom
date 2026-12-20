package restController

import "net/http"

var forwardedAuthHeaders = []string{
	"X-Forwarded-User",
	"X-Forwarded-Email",
	"X-Forwarded-Employee-Id",
	"X-Forwarded-Vk-Id",
	"X-Forwarded-Role-Group-Id",
	"X-Forwarded-Role-Id",
}

type forwardedHeaderTransport struct {
	base    http.RoundTripper
	headers http.Header
}

func (t forwardedHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for key, values := range t.headers {
		clone.Header.Del(key)
		for _, value := range values {
			clone.Header.Add(key, value)
		}
	}
	return t.base.RoundTrip(clone)
}

func forwardedHTTPClient(base *http.Client, incoming http.Header) *http.Client {
	headers := make(http.Header)
	for _, key := range forwardedAuthHeaders {
		for _, value := range incoming.Values(key) {
			headers.Add(key, value)
		}
	}
	if len(headers) == 0 {
		return base
	}
	client := *base
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = forwardedHeaderTransport{base: transport, headers: headers}
	return &client
}
