package loreauth

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"testing"
)

func TestGRPCAuthResponseTransport(t *testing.T) {
	h := newDeviceHarness(t)
	backend := httptest.NewServer(h.service)
	defer backend.Close()
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		handler http.Handler
		http2   bool
	}{
		{"direct HTTP/1.1", nil, false},
		{"direct HTTP/2", h.service, true},
		{"HTTP/2 proxy with HTTP/1.1 upstream", httputil.NewSingleHostReverseProxy(target), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := backend
			wantProto := "HTTP/1.1"
			if tc.http2 {
				wantProto = "HTTP/2.0"
				server = httptest.NewUnstartedServer(tc.handler)
				server.EnableHTTP2 = true
				server.StartTLS()
				defer server.Close()
			}
			checkAuthResponseTransport(t, server.Client(), server.URL, wantProto)
		})
	}
}

func checkAuthResponseTransport(t *testing.T, client *http.Client, base, wantProto string) {
	t.Helper()
	call := func(t *testing.T, method string, payload []byte) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+authServicePath+method, bytes.NewReader(grpcFrame(payload)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/grpc")
		req.Header.Set("TE", "trailers")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.Proto != wantProto || response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/grpc" {
			t.Fatalf("unexpected protocol or HTTP metadata: %s %s %v", response.Proto, response.Status, response.Header)
		}
		return response, body
	}
	success := func(t *testing.T, response *http.Response, body []byte) []byte {
		t.Helper()
		if len(response.Header.Values("Grpc-Status")) != 0 || len(response.Header.Values("Grpc-Message")) != 0 {
			t.Fatalf("gRPC success status was sent before the response message: %v", response.Header)
		}
		if values := response.Trailer.Values("Grpc-Status"); len(values) != 1 || values[0] != "0" {
			t.Fatalf("expected exactly one successful grpc-status trailer, got %v", response.Trailer)
		}
		if len(body) < 5 || !bytes.Equal(body, grpcFrame(body[5:])) {
			t.Fatalf("response did not contain exactly one uncompressed gRPC message (%d bytes)", len(body))
		}
		return body[5:]
	}

	t.Run("health", func(t *testing.T) {
		response, body := call(t, "HealthCheck", nil)
		if got := success(t, response, body); !bytes.Equal(got, encodeStringField(1, "SERVING")) || len(body) != 14 {
			t.Fatalf("bad health response: %x", body)
		}
	})
	t.Run("native sign-in", func(t *testing.T) {
		const state = "d1141234-abcd-4b3d-8b33-1234567890ab"
		response, body := call(t, "StartAuthSession", encodeStringField(1, state))
		fields, err := decodeProto(success(t, response, body))
		if err != nil {
			t.Fatal(err)
		}
		code := protoString(fields, 1)
		link, err := url.Parse(protoString(fields, 2))
		if code == "" || err != nil || link.Host != "code.example.com" || link.Path != DeviceVerificationPath {
			t.Fatal("native sign-in did not return a device code and verification link")
		}
		t.Run("pending approval still has an empty protobuf message", func(t *testing.T) {
			response, body := call(t, "GetAuthSession", appendProtoString(encodeStringField(1, code), 2, state))
			if got := success(t, response, body); len(got) != 0 {
				t.Fatal("unapproved session returned a nonempty payload")
			}
		})
	})
	t.Run("trailers-only error", func(t *testing.T) {
		response, body := call(t, "StartAuthSession", nil)
		if len(body) != 0 || response.Header.Get("Grpc-Status") != strconv.Itoa(grpcInvalidArgument) ||
			response.Header.Get("Grpc-Message") == "" || len(response.Trailer) != 0 {
			t.Fatalf("expected a trailers-only error, got %d bytes, headers %v, trailers %v", len(body), response.Header, response.Trailer)
		}
	})
}
