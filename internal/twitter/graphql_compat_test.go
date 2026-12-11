package twitter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/tidwall/gjson"
)

func TestCheckApiResp_FlatTypedAndMultiErrors(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantCode  int
		wantFatal bool
	}{
		{
			name:      "suspended account flat code 64",
			body:      `{"errors":[{"message":"Your account is suspended and is not permitted to access this feature.","code":64}]}`,
			wantCode:  ErrAccountSuspended,
			wantFatal: true,
		},
		{
			name:      "invalid auth flat code 32",
			body:      `{"errors":[{"message":"Could not authenticate you.","code":32}]}`,
			wantCode:  ErrInvalidAuth,
			wantFatal: true,
		},
		{
			name:      "invalid token code 89",
			body:      `{"errors":[{"message":"Invalid or expired token.","code":89}]}`,
			wantCode:  ErrInvalidToken,
			wantFatal: true,
		},
		{
			name:      "csrf mismatch code 353",
			body:      `{"errors":[{"message":"CSRF token mismatch.","code":353}]}`,
			wantCode:  ErrCSRFMismatch,
			wantFatal: true,
		},
		{
			name:      "fatal error at index 1 prioritized over non-fatal index 0",
			body:      `{"data":{"id":"1"},"errors":[{"code":214,"message":"warn"},{"code":64,"message":"Suspended"}]}`,
			wantCode:  ErrAccountSuspended,
			wantFatal: true,
		},
		{
			name:      "extensions numeric code takes precedence",
			body:      `{"errors":[{"extensions":{"code":326},"code":99,"message":"Account locked"}]}`,
			wantCode:  ErrAccountLocked,
			wantFatal: true,
		},
		{
			name:      "string extensions code falls back to numeric flat code",
			body:      `{"errors":[{"extensions":{"code":"UNAUTHENTICATED"},"code":64,"message":"Suspended"}]}`,
			wantCode:  ErrAccountSuspended,
			wantFatal: true,
		},
		{
			name:      "null extensions code without flat code yields -1 not 0",
			body:      `{"errors":[{"extensions":{"code":null},"message":"Unknown"}]}`,
			wantCode:  -1,
			wantFatal: false,
		},
		{
			name:      "code 214 with null data is still an error",
			body:      `{"data":null,"errors":[{"extensions":{"code":214},"message":"Auth failed"}]}`,
			wantCode:  214,
			wantFatal: false,
		},
		{
			name:      "transient timeout code is not fatal",
			body:      `{"errors":[{"code":29,"message":"Timeout"}]}`,
			wantCode:  ErrTimeout,
			wantFatal: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckApiResp([]byte(tc.body))
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			apiErr, ok := err.(*TwitterApiError)
			if !ok {
				t.Fatalf("expected *TwitterApiError, got %T", err)
			}
			if apiErr.Code != tc.wantCode {
				t.Errorf("Code = %d, want %d", apiErr.Code, tc.wantCode)
			}
			if got := IsFatalAccountError(apiErr.Code); got != tc.wantFatal {
				t.Errorf("IsFatalAccountError(%d) = %v, want %v", apiErr.Code, got, tc.wantFatal)
			}
		})
	}
}

func TestParseUserResults_NewSchemaAndEdgeCases(t *testing.T) {
	newSchema := gjson.Parse(`{
		"result": {
			"__typename": "User",
			"rest_id": "783214",
			"is_blue_verified": true,
			"core": {
				"name": "X &amp; News",
				"screen_name": "X",
				"created_at": "Tue Feb 20 14:35:54 +0000 2007"
			},
			"avatar": {
				"image_url": "https://pbs.twimg.com/profile_images/new_avatar.jpg"
			},
			"location": {
				"location": "San Francisco &amp; Global"
			},
			"privacy": {
				"protected": null
			},
			"relationship_perspectives": {
				"following": false,
				"muting": true,
				"blocking": false
			},
			"legacy": {
				"verified": false,
				"protected": true,
				"follow_request_sent": true,
				"friends_count": 42,
				"media_count": 1234,
				"description": "What&#39;s happening?!",
				"profile_banner_url": "https://pbs.twimg.com/profile_banners/783214/1",
				"url": "https://t.co/example"
			}
		}
	}`)

	u, uid, err := parseUserResults(&newSchema)
	if err != nil {
		t.Fatalf("parseUserResults(newSchema) error = %v", err)
	}
	if uid != 783214 || u.Id != 783214 {
		t.Errorf("uid/u.Id = %d/%d, want 783214", uid, u.Id)
	}
	if u.ScreenName != "X" || u.Name != "X & News" {
		t.Errorf("ScreenName/Name = %q/%q", u.ScreenName, u.Name)
	}
	if u.Description != "What's happening?!" {
		t.Errorf("Description = %q", u.Description)
	}
	if !u.IsProtected {
		t.Errorf("expected null privacy.protected to fall back to legacy.protected=true")
	}
	if u.Followstate != FS_REQUESTED {
		t.Errorf("Followstate = %v, want FS_REQUESTED", u.Followstate)
	}
	if !u.Muting {
		t.Errorf("Muting = false, want true")
	}
	if !u.Verified {
		t.Errorf("Verified = false, want true when is_blue_verified=true even if legacy.verified=false")
	}
}

func TestGetInstructions_TimelineFallback(t *testing.T) {
	v2Payload := []byte(`{"data":{"user":{"result":{"timeline_v2":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[]}]}}}}}}`)
	v1Payload := []byte(`{"data":{"user":{"result":{"timeline":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[]}]}}}}}}`)
	nullPrimary := []byte(`{"data":{"user":{"result":{"timeline_v2":{"timeline":{"instructions":null}},"timeline":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[]}]}}}}}}`)

	if inst, err := getInstructions(v2Payload, "data.user.result.timeline_v2.timeline.instructions"); err != nil || !inst.IsArray() {
		t.Fatalf("expected timeline_v2 instructions, got err=%v", err)
	}
	if inst, err := getInstructions(v1Payload, "data.user.result.timeline_v2.timeline.instructions"); err != nil || !inst.IsArray() {
		t.Fatalf("expected fallback to timeline instructions, got err=%v", err)
	}
	if inst, err := getInstructions(nullPrimary, "data.user.result.timeline_v2.timeline.instructions"); err != nil || !inst.IsArray() {
		t.Fatalf("expected null primary instructions to fall back to timeline, got err=%v", err)
	}
}

func TestSetClientAuth_BrowserHeadersAndTxIDHook(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()

	cli := resty.New()
	SetClientAuth(cli, "dummy_auth", "dummy_ct0")
	SetClientAuth(cli, "dummy_auth2", "dummy_ct0_2")
	if len(cli.Cookies) != 2 {
		t.Fatalf("expected 2 deduplicated cookies, got %d", len(cli.Cookies))
	}

	resp, err := cli.R().Get(srv.URL + "/i/api/graphql/test/UserMedia")
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode())
	}

	required := map[string]string{
		"User-Agent":              defaultBrowserUserAgent,
		"Accept":                  "*/*",
		"Referer":                 HOST + "/",
		"X-Twitter-Active-User":   "yes",
		"X-Twitter-Auth-Type":     "OAuth2Session",
		"X-Csrf-Token":          "dummy_ct0_2",
	}
	for k, want := range required {
		if got := gotHeaders.Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}
}

func TestProductionClientWiring_Suspended401And429FailFast(t *testing.T) {
	t.Run("code 64 suspended no retry and failover", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":[{"message":"Your account is suspended and is not permitted to access this feature.","code":64}]}`))
		}))
		defer srv.Close()

		badCli := newConfiguredClient("bad_auth", "bad_ct0")
		healthyCli := resty.New()
		masterCli := resty.New()
		t.Cleanup(func() {
			clientErrors.Delete(badCli)
			clientErrors.Delete(healthyCli)
			clientErrors.Delete(masterCli)
		})

		_, err := badCli.R().Get(srv.URL + "/i/api/graphql/test/UserByScreenName")
		if err == nil {
			t.Fatal("expected suspended error")
		}
		if hits.Load() != 1 {
			t.Errorf("expected 1 request (no retries on code 64), got %d", hits.Load())
		}
		if GetClientError(badCli) == nil {
			t.Fatal("expected badCli to be marked unavailable via SetClientError")
		}

		picked := SelectClientMFQ(context.Background(), masterCli, []*resty.Client{badCli, healthyCli}, nil, UserMediaPath())
		if picked != healthyCli {
			t.Fatalf("expected SelectClientMFQ to skip suspended client and select healthyCli")
		}

		SetClientError(masterCli, NewTwitterApiError(ErrAccountSuspended, `{}`))
		protectedUser := &User{Id: 99, ScreenName: "priv", IsProtected: true}
		if got := SelectClientMFQ(context.Background(), masterCli, []*resty.Client{healthyCli}, protectedUser, UserMediaPath()); got != nil {
			t.Fatalf("expected nil when master is unavailable for protected user, got %v", got)
		}
	})

	t.Run("plain HTTP 401 evicts client without retry", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`Unauthorized`))
		}))
		defer srv.Close()

		cli := newConfiguredClient("expired_auth", "expired_ct0")
		t.Cleanup(func() { clientErrors.Delete(cli) })

		_, err := cli.R().Get(srv.URL + "/i/api/graphql/test/UserMedia")
		if err == nil {
			t.Fatal("expected 401 error")
		}
		if hits.Load() != 1 {
			t.Errorf("expected 1 request on 401, got %d", hits.Load())
		}
		if GetClientError(cli) == nil {
			t.Fatal("expected 401 client to be marked unavailable")
		}
	})

	t.Run("HTTP 429 sets cooldown and fails fast without 5x retry", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`Too Many Requests`))
		}))
		defer srv.Close()

		cli := newConfiguredClient("rl_auth", "rl_ct0")
		t.Cleanup(func() { clientCooldowns.Delete(cli) })

		_, err := cli.R().Get(srv.URL + "/i/api/graphql/test/UserMedia")
		if err == nil {
			t.Fatal("expected 429 error")
		}
		if hits.Load() != 1 {
			t.Errorf("expected 1 request (fail fast to cooldown), got %d", hits.Load())
		}
		if !clientInCooldown(cli) {
			t.Fatal("expected client to enter cooldown on 429")
		}
	})
}

func TestVideoVariant_PrefersMP4OverM3U8OnZeroBitrate(t *testing.T) {
	media := gjson.Parse(`[
		{
			"type": "animated_gif",
			"video_info": {
				"variants": [
					{"bitrate": 0, "content_type": "video/mp4", "url": "https://video.twimg.com/gif.mp4"},
					{"content_type": "application/x-mpegURL", "url": "https://video.twimg.com/gif.m3u8"}
				]
			}
		},
		{
			"type": "photo",
			"media_url_https": ""
		}
	]`)
	urls, _ := getUrlsFromMedia(&media)
	if len(urls) != 1 || urls[0] != "https://video.twimg.com/gif.mp4" {
		t.Fatalf("got urls=%v, want [https://video.twimg.com/gif.mp4]", urls)
	}
}

func TestParseList_RejectsEmptyOrNull(t *testing.T) {
	for _, raw := range []string{`{}`, `null`, `{"id_str":""}`} {
		res := gjson.Parse(raw)
		if _, err := parseList(&res); err == nil {
			t.Errorf("parseList(%s) expected error, got nil", raw)
		}
	}
}

func TestVariablesJSONMarshaling_EscapesSpecialChars(t *testing.T) {
	a := &userByScreenName{screenName: `a"b\c`}
	raw := a.QueryParam().Get("variables")
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("variables is not valid JSON: %v (raw=%s)", err, raw)
	}
	if parsed["screen_name"] != `a"b\c` {
		t.Errorf("screen_name = %q, want %q", parsed["screen_name"], `a"b\c`)
	}
}

func TestResolveGraphQLPath_EnvOverrideAndValidation(t *testing.T) {
	t.Setenv("TMD_GQL_USER_MEDIA", "CustomHash_123")
	if got := UserMediaPath(); got != "/i/api/graphql/CustomHash_123/UserMedia" {
		t.Errorf("UserMediaPath() = %q, want /i/api/graphql/CustomHash_123/UserMedia", got)
	}

	t.Setenv("TMD_GQL_USER_MEDIA", "../evil/path")
	if got := UserMediaPath(); got != "/i/api/graphql/"+defaultUserMediaQueryID+"/UserMedia" {
		t.Errorf("invalid env override should fall back to default, got %q", got)
	}
}
