package twitter

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/assert"
)

func TestTwitterLogHelpers(t *testing.T) {
	client := resty.New()
	clientScreenNames.Store(client, "alice")
	t.Cleanup(func() {
		clientScreenNames.Delete(client)
	})

	if got := ClientNameForLog(client); got != "@alice" {
		t.Fatalf("ClientNameForLog() = %q, want @alice", got)
	}
	if got := ClientNameForLog(nil); got != "unknown" {
		t.Fatalf("ClientNameForLog(nil) = %q, want unknown", got)
	}
}

func TestEndpointForLog(t *testing.T) {
	got := endpointForLog("https://x.com/i/api/graphql/Test/UserMedia?token=secret-token")
	if got != "x.com/i/api/graphql/Test/UserMedia" {
		t.Fatalf("endpointForLog() = %q", got)
	}

	if got := endpointForLog("/i/api/graphql/Test/UserMedia"); got != "/i/api/graphql/Test/UserMedia" {
		t.Fatalf("endpointForLog(path) = %q", got)
	}
}

func TestSetClientLogger(t *testing.T) {
	client := resty.New()
	var buf bytes.Buffer

	SetClientLogger(client, &buf)
	assert.NotNil(t, client)
}

func TestSetClientLogger_NilWriter(t *testing.T) {
	client := resty.New()
	SetClientLogger(client, io.Discard)
	assert.NotNil(t, client)
}

func TestSetClientLogger_MultipleCalls(t *testing.T) {
	client := resty.New()
	var buf1, buf2 bytes.Buffer

	SetClientLogger(client, &buf1)
	SetClientLogger(client, &buf2)
	assert.NotNil(t, client)
}

func TestSetClientLogger_FullLogging(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "abc123")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	client := resty.New()
	var buf bytes.Buffer
	SetClientLogger(client, &buf)

	resp, err := client.R().
		SetHeader("Authorization", "Bearer supersecret-token").
		SetHeader("Cookie", "auth_token=supersecret-cookie; ct0=supersecret-ct0").
		SetHeader("X-Csrf-Token", "supersecret-csrf").
		Get(server.URL + "/media")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode())

	out := buf.String()
	assert.Contains(t, out, "~~~ REQUEST ~~~")
	assert.Contains(t, out, "GET")
	assert.Contains(t, out, "/media")
	assert.Contains(t, out, "~~~ RESPONSE ~~~")
	assert.Contains(t, out, "200 OK")
	assert.Contains(t, out, "TIME DURATION")
	assert.Contains(t, out, `{"ok":true}`)
	assert.NotContains(t, out, "supersecret-token")
	assert.NotContains(t, out, "supersecret-cookie")
	assert.NotContains(t, out, "supersecret-ct0")
	assert.NotContains(t, out, "supersecret-csrf")
	assert.Contains(t, out, "[redacted:")
}

func TestSetClientLogger_RedactsURLAndBodies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"response-secret","ok":true}`))
	}))
	defer server.Close()

	client := resty.New()
	var buf bytes.Buffer
	SetClientLogger(client, &buf)

	target := strings.Replace(server.URL, "://", "://url-user:url-password@", 1)
	resp, err := client.R().
		SetHeader("Content-Type", "application/json").
		SetBody(`{"password":"request-secret"}`).
		Post(target + "/session?token=query-secret")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode())

	out := buf.String()
	for _, secret := range []string{"query-secret", "request-secret", "response-secret", "url-user", "url-password"} {
		assert.NotContains(t, out, secret)
	}
	assert.Contains(t, out, "[redacted:")
}

func TestSetClientLogger_LargeResponseStaysUnderLumberjackLimit(t *testing.T) {
	big := strings.Repeat(`"field":"value",`, 40000)
	body := `{"data":{"user":{"timeline":{` + big + `}}}}`
	if len(body) < 600*1024 {
		t.Fatalf("test body too small: %d bytes", len(body))
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	client := resty.New()
	var buf bytes.Buffer
	SetClientLogger(client, &buf)

	resp, err := client.R().Get(server.URL)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode())

	out := buf.String()
	assert.Less(t, len(out), 2*1024*1024, "debug block must stay under lumberjack MaxSize or the write is dropped")
	assert.Contains(t, out, "TOO LARGE")
}
