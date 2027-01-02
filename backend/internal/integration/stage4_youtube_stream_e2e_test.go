package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStage4YouTubeSearchAndStreamRelayE2E(t *testing.T) {
	var mockBaseURL string
	var searchCalls atomic.Int32
	var playerCalls atomic.Int32
	var mediaCalls atomic.Int32

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/search":
			searchCalls.Add(1)
			var payload struct {
				Context struct {
					Client struct {
						ClientName string `json:"clientName"`
					} `json:"client"`
				} `json:"context"`
				Query  string `json:"query"`
				Params string `json:"params"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode search payload: %v", err)
			}
			if payload.Context.Client.ClientName != "WEB_REMIX" ||
				payload.Query != "Rick Astley Never Gonna Give You Up" ||
				payload.Params == "" {
				t.Errorf("unexpected search payload: %+v", payload)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"contents": map[string]any{
					"tabbedSearchResultsRenderer": map[string]any{
						"tabs": []any{
							map[string]any{
								"tabRenderer": map[string]any{
									"content": map[string]any{
										"sectionListRenderer": map[string]any{
											"contents": []any{
												map[string]any{
													"musicShelfRenderer": map[string]any{
														"contents": []any{
															map[string]any{
																"musicResponsiveListItemRenderer": map[string]any{
																	"thumbnail": map[string]any{
																		"musicThumbnailRenderer": map[string]any{
																			"thumbnail": map[string]any{
																				"thumbnails": []any{
																					map[string]any{
																						"url":    "https://i.ytimg.com/vi/lYBUbBu4W08/hq.jpg",
																						"width":  120,
																						"height": 120,
																					},
																				},
																			},
																		},
																	},
																	"flexColumns": []any{
																		map[string]any{
																			"musicResponsiveListItemFlexColumnRenderer": map[string]any{
																				"text": map[string]any{
																					"runs": []any{
																						map[string]any{"text": "Never Gonna Give You Up"},
																					},
																				},
																			},
																		},
																		map[string]any{
																			"musicResponsiveListItemFlexColumnRenderer": map[string]any{
																				"text": map[string]any{
																					"runs": []any{
																						map[string]any{"text": "Rick Astley"},
																						map[string]any{"text": " • "},
																						map[string]any{"text": "3:34"},
																					},
																				},
																			},
																		},
																	},
																	"playlistItemData": map[string]any{
																		"videoId": "lYBUbBu4W08",
																	},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			})
		case "/youtubei/v1/player":
			playerCalls.Add(1)
			var payload struct {
				Context struct {
					Client struct {
						ClientName    string `json:"clientName"`
						ClientVersion string `json:"clientVersion"`
						HL            string `json:"hl"`
						GL            string `json:"gl"`
					} `json:"client"`
				} `json:"context"`
				VideoID string `json:"videoId"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode player payload: %v", err)
			}
			if payload.Context.Client.ClientName != "IOS_PRODUCER" ||
				payload.Context.Client.ClientVersion != "0.147.945" ||
				payload.Context.Client.HL != "en" ||
				payload.Context.Client.GL != "US" {
				t.Errorf("unexpected player client context: %+v", payload.Context.Client)
			}
			if payload.VideoID != "lYBUbBu4W08" {
				t.Errorf("videoId = %q", payload.VideoID)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"playabilityStatus": map[string]any{"status": "OK"},
				"streamingData": map[string]any{
					"adaptiveFormats": []map[string]any{
						{
							"itag":          251,
							"url":           mockBaseURL + "/media/opus",
							"mimeType":      `audio/webm; codecs="opus"`,
							"bitrate":       160,
							"contentLength": "100",
						},
					},
				},
			})
		case "/media/opus":
			mediaCalls.Add(1)
			rangeHeader := r.Header.Get("Range")
			if rangeHeader == "bytes=10-19" {
				w.Header().Set("Content-Type", `audio/webm; codecs="opus"`)
				w.Header().Set("Content-Range", "bytes 10-19/100")
				w.Header().Set("Content-Length", "10")
				w.Header().Set("Accept-Ranges", "bytes")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = io.WriteString(w, "0123456789")
				return
			}
			w.Header().Set("Content-Type", `audio/webm; codecs="opus"`)
			w.Header().Set("Content-Length", "10")
			w.Header().Set("Accept-Ranges", "bytes")
			_, _ = io.WriteString(w, "abcdefghij")
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()
	mockBaseURL = mock.URL

	env := newTestEnvWithOptions(t, testEnvOptions{YouTubeBaseURL: mock.URL})
	admin, _ := env.register("alice", e2eBootstrapInvite)

	// Search goes through the backend and rewrites the cover URL to the proxy.
	resp := env.request(http.MethodGet, "/api/v1/search?q="+url.QueryEscape("Rick Astley Never Gonna Give You Up"), nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	var search struct {
		Items []struct {
			VideoID     string `json:"video_id"`
			Title       string `json:"title"`
			Artist      string `json:"artist"`
			DurationSec int    `json:"duration_sec"`
			CoverURL    string `json:"cover_url"`
		} `json:"items"`
	}
	search = decodeResponse[struct {
		Items []struct {
			VideoID     string `json:"video_id"`
			Title       string `json:"title"`
			Artist      string `json:"artist"`
			DurationSec int    `json:"duration_sec"`
			CoverURL    string `json:"cover_url"`
		} `json:"items"`
	}](t, resp)
	if len(search.Items) != 1 || search.Items[0].VideoID != "lYBUbBu4W08" || search.Items[0].DurationSec != 214 {
		t.Fatalf("search items = %+v", search.Items)
	}
	wantCover := env.baseURL + "/api/v1/covers?u=" + url.QueryEscape("https://i.ytimg.com/vi/lYBUbBu4W08/hq.jpg")
	if search.Items[0].CoverURL != wantCover {
		t.Fatalf("cover_url = %q, want %q", search.Items[0].CoverURL, wantCover)
	}

	// Direct stream by video id forwards Range and returns 206 with headers.
	req, err := http.NewRequest(http.MethodGet, env.baseURL+"/api/v1/stream/lYBUbBu4W08", nil)
	if err != nil {
		t.Fatalf("create stream request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+admin.accessToken)
	req.Header.Set("Range", "bytes=10-19")
	streamResp, err := env.client.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	streamBody, _ := io.ReadAll(streamResp.Body)
	_ = streamResp.Body.Close()
	if streamResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("stream status = %d, want 206; body=%s", streamResp.StatusCode, streamBody)
	}
	if string(streamBody) != "0123456789" {
		t.Fatalf("stream body = %q", streamBody)
	}
	if streamResp.Header.Get("Content-Range") != "bytes 10-19/100" ||
		streamResp.Header.Get("Accept-Ranges") != "bytes" ||
		streamResp.Header.Get("Content-Length") != "10" ||
		!strings.HasPrefix(streamResp.Header.Get("Content-Type"), "audio/webm") {
		t.Fatalf("stream headers = %v", streamResp.Header)
	}
	if playerCalls.Load() != 1 {
		t.Fatalf("player calls = %d, want 1", playerCalls.Load())
	}

	// A Deezer/SoundCloud wave-like track without yt_music source is searched,
	// matched by duration, saved in track_sources and streamed immediately.
	trackID := env.resolveTrack(
		admin.accessToken,
		"soundcloud",
		"sc-wave-1",
		"Rick Astley",
		"Never Gonna Give You Up",
		"",
		200,
		"https://cdn-images.dzcdn.net/images/cover/a.jpg",
	)
	req, err = http.NewRequest(http.MethodGet, env.baseURL+"/api/v1/tracks/"+trackID.String()+"/stream", nil)
	if err != nil {
		t.Fatalf("create track stream request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+admin.accessToken)
	req.Header.Set("Range", "bytes=10-19")
	trackResp, err := env.client.Do(req)
	if err != nil {
		t.Fatalf("track stream request: %v", err)
	}
	trackBody, _ := io.ReadAll(trackResp.Body)
	_ = trackResp.Body.Close()
	if trackResp.StatusCode != http.StatusPartialContent || string(trackBody) != "0123456789" {
		t.Fatalf("track stream status/body = %d/%q", trackResp.StatusCode, trackBody)
	}
	if searchCalls.Load() != 2 {
		t.Fatalf("search calls = %d, want 2 (initial search + auto-resolve)", searchCalls.Load())
	}
	// Player URL is cached in memory, so the second stream reuses it.
	if playerCalls.Load() != 1 {
		t.Fatalf("player calls after cached stream = %d, want 1", playerCalls.Load())
	}
	if mediaCalls.Load() != 2 {
		t.Fatalf("media calls = %d, want 2", mediaCalls.Load())
	}

	var externalID string
	if err := env.pool.QueryRow(
		context.Background(),
		`SELECT external_id FROM track_sources WHERE track_id = $1 AND provider = 'yt_music'`,
		trackID,
	).Scan(&externalID); err != nil {
		t.Fatalf("load auto-resolved track source: %v", err)
	}
	if externalID != "lYBUbBu4W08" {
		t.Fatalf("saved external_id = %q, want lYBUbBu4W08", externalID)
	}

	// The source now exists: a second request must not search again.
	resp = env.request(http.MethodGet, "/api/v1/tracks/"+trackID.String()+"/stream", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	if string(resp.body) != "abcdefghij" {
		t.Fatalf("full stream body = %q", resp.body)
	}
	if searchCalls.Load() != 2 {
		t.Fatalf("search calls after saved source = %d, want 2", searchCalls.Load())
	}
}
