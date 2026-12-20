package intel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCanonicalizeURL(t *testing.T) {
	cases := []struct {
		in        string
		wantCanon string
		wantKey   string
	}{
		{
			in:        "https://arxiv.org/pdf/2501.12345v2.pdf",
			wantCanon: "https://arxiv.org/abs/2501.12345",
			wantKey:   "arxiv:2501.12345",
		},
		{
			in:        "https://doi.org/10.48550/arXiv.2501.12345",
			wantCanon: "https://arxiv.org/abs/2501.12345",
			wantKey:   "arxiv:2501.12345",
		},
		{
			in:        "https://huggingface.co/papers/2501.12345",
			wantCanon: "https://arxiv.org/abs/2501.12345",
			wantKey:   "arxiv:2501.12345",
		},
		{
			in:        "https://github.com/Honkware/lilskil.git",
			wantCanon: "https://github.com/honkware/lilskil",
			wantKey:   "gh:honkware/lilskil",
		},
		{
			in:        "https://github.com/Honkware/lilskil/pull/42/files",
			wantCanon: "https://github.com/honkware/lilskil/pull/42",
			wantKey:   "gh:honkware/lilskil#42",
		},
		{
			in:        "https://mobile.twitter.com/karpathy/status/1234567890?s=20&t=abc",
			wantCanon: "https://x.com/karpathy/status/1234567890",
			wantKey:   "x:karpathy/status/1234567890",
		},
		{
			in:        "https://www.example.com/post/?utm_source=hn&ref=front&id=9",
			wantCanon: "https://example.com/post?id=9",
			wantKey:   "https://example.com/post?id=9",
		},
	}

	for _, tc := range cases {
		gotCanon, gotKey := CanonicalizeURL(tc.in)
		if gotCanon != tc.wantCanon || gotKey != tc.wantKey {
			t.Errorf("CanonicalizeURL(%q) = (%q, %q), want (%q, %q)", tc.in, gotCanon, gotKey, tc.wantCanon, tc.wantKey)
		}
	}
}

func TestBoolQueryParserAndEvaluator(t *testing.T) {
	expr, err := parseBoolQuery(`("zero dep" OR pure-go) AND NOT python -cgo`)
	if err != nil {
		t.Fatalf("parseBoolQuery failed: %v", err)
	}
	if !expr.Eval("building a zero dep cli in go") {
		t.Errorf("expected positive match for quoted phrase")
	}
	if !expr.Eval("pure-go implementation without extras") {
		t.Errorf("expected positive match for OR branch")
	}
	if expr.Eval("zero dep python wrapper") {
		t.Errorf("expected NOT python to exclude match")
	}
	if expr.Eval("pure-go with cgo enabled") {
		t.Errorf("expected -cgo to exclude match")
	}

	if _, err := parseBoolQuery(`(unclosed AND query`); err == nil {
		t.Errorf("expected error for unmatched parenthesis")
	}
}

func TestKnitterFailoverArchiveImagesAndProbe(t *testing.T) {
	// Blocked/rate-limited primary instance.
	blockedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer blockedSrv.Close()

	// Healthy secondary instance serving RSS + image.
	var healthyURL string
	healthySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))
		case "/alice/rss":
			w.Header().Set("Content-Type", "application/rss+xml")
			rss := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <item>
      <title>Pure Go bench</title>
      <dc:creator>@alice</dc:creator>
      <pubDate>Sat, 19 Dec 2026 12:00:00 GMT</pubDate>
      <link>%s/alice/status/101</link>
      <description>&lt;p&gt;Zero-dependency Go 1.24 CLI benchmarks are wild&lt;/p&gt;&lt;img src="/pic/chart.png"/&gt;</description>
    </item>
    <item>
      <title>Coffee thoughts</title>
      <dc:creator>@alice</dc:creator>
      <pubDate>Sat, 19 Dec 2026 11:00:00 GMT</pubDate>
      <link>%s/alice/status/102</link>
      <description>Espresso dial-in notes</description>
    </item>
  </channel>
</rss>`, healthyURL, healthyURL)
			_, _ = w.Write([]byte(rss))
		case "/pic/chart.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer healthySrv.Close()
	healthyURL = healthySrv.URL

	tmpDir := t.TempDir()
	archivePath := filepath.Join(tmpDir, "archive.jsonl")
	imgDir := filepath.Join(tmpDir, "imgs")

	// 1. Probe both instances.
	var probeOut bytes.Buffer
	code := ExecuteKnitter(context.Background(), KnitterOptions{
		Instances:  []string{blockedSrv.URL, healthySrv.URL},
		Probe:      true,
		Format:     "json",
		HTTPClient: healthySrv.Client(),
		Out:        &probeOut,
		ErrOut:     &bytes.Buffer{},
	})
	if code != 0 {
		t.Fatalf("probe exit code = %d, want 0", code)
	}
	var probeResp struct {
		Results []KnitterProbeResult `json:"results"`
	}
	if err := json.Unmarshal(probeOut.Bytes(), &probeResp); err != nil {
		t.Fatalf("unmarshal probe JSON: %v", err)
	}
	if len(probeResp.Results) != 2 || probeResp.Results[0].OK || !probeResp.Results[1].OK {
		t.Fatalf("unexpected probe results: %+v", probeResp.Results)
	}

	// 2. Fetch with failover + image download + JSONL archive.
	var fetchOut bytes.Buffer
	code = ExecuteKnitter(context.Background(), KnitterOptions{
		Users:       []string{"@alice"},
		Instances:   []string{blockedSrv.URL, healthySrv.URL},
		Limit:       10,
		ImagesDir:   imgDir,
		Format:      "json",
		ArchivePath: archivePath,
		HTTPClient:  healthySrv.Client(),
		Out:         &fetchOut,
		ErrOut:      &bytes.Buffer{},
	})
	if code != 0 {
		t.Fatalf("fetch exit code = %d, want 0", code)
	}
	var fetchResp struct {
		Count int           `json:"count"`
		Posts []KnitterPost `json:"posts"`
	}
	if err := json.Unmarshal(fetchOut.Bytes(), &fetchResp); err != nil {
		t.Fatalf("unmarshal fetch JSON: %v", err)
	}
	if fetchResp.Count != 2 {
		t.Fatalf("got %d posts, want 2", fetchResp.Count)
	}
	if !fetchResp.Posts[0].IsNew || fetchResp.Posts[0].URL != "https://x.com/alice/status/101" {
		t.Fatalf("unexpected first post: %+v", fetchResp.Posts[0])
	}
	if len(fetchResp.Posts[0].LocalImages) != 1 {
		t.Fatalf("expected 1 downloaded image, got %v", fetchResp.Posts[0].LocalImages)
	}
	if st, err := os.Stat(fetchResp.Posts[0].LocalImages[0]); err != nil || st.Size() == 0 {
		t.Fatalf("downloaded image missing or empty: %v", err)
	}

	// 3. Second fetch with --new should return 0 posts because both are now archived.
	var newOut bytes.Buffer
	code = ExecuteKnitter(context.Background(), KnitterOptions{
		Users:       []string{"alice"},
		Instances:   []string{healthySrv.URL},
		OnlyNew:     true,
		Format:      "json",
		ArchivePath: archivePath,
		HTTPClient:  healthySrv.Client(),
		Out:         &newOut,
		ErrOut:      &bytes.Buffer{},
	})
	if code != 0 {
		t.Fatalf("only-new fetch exit code = %d", code)
	}
	var newResp struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal(newOut.Bytes(), &newResp)
	if newResp.Count != 0 {
		t.Fatalf("expected 0 new posts on repeat fetch, got %d", newResp.Count)
	}

	// 4. Local archive search with boolean query (zero network).
	var localOut bytes.Buffer
	code = ExecuteKnitter(context.Background(), KnitterOptions{
		LocalOnly:   true,
		Query:       `benchmarks AND NOT espresso`,
		Format:      "json",
		ArchivePath: archivePath,
		Out:         &localOut,
		ErrOut:      &bytes.Buffer{},
	})
	if code != 0 {
		t.Fatalf("local search exit code = %d", code)
	}
	var localResp struct {
		Count int           `json:"count"`
		Posts []KnitterPost `json:"posts"`
	}
	_ = json.Unmarshal(localOut.Bytes(), &localResp)
	if localResp.Count != 1 || !strings.Contains(localResp.Posts[0].Text, "benchmarks") {
		t.Fatalf("unexpected local search result: %+v", localResp)
	}
}

func TestPulseConcurrentSearchDedupAndBlockedHandling(t *testing.T) {
	now := time.Now().UTC()
	nowRFC := now.Format(time.RFC3339)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/hn"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"hits": [
					{
						"objectID": "999",
						"title": "FlashAttention-4 Paper",
						"url": "https://arxiv.org/pdf/2501.12345v1.pdf",
						"author": "pg",
						"points": 420,
						"num_comments": 150,
						"created_at_i": %d
					}
				]
			}`, now.Unix()-3600)

		case strings.HasPrefix(r.URL.Path, "/gh/search/repositories"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"items": [
					{
						"full_name": "Honkware/flash-attn-go",
						"html_url": "https://github.com/Honkware/flash-attn-go",
						"description": "FlashAttention-4 pure Go kernels",
						"stargazers_count": 310,
						"forks_count": 20,
						"updated_at": "%s",
						"owner": {"login": "Honkware"}
					}
				]
			}`, nowRFC)

		case strings.HasPrefix(r.URL.Path, "/gh/repos/Honkware/flash-attn-go/pulls"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `[
				{
					"number": 7,
					"title": "SIMD tiled softmax",
					"html_url": "https://github.com/Honkware/flash-attn-go/pull/7",
					"state": "open",
					"body": "Adds tiled softmax kernel",
					"updated_at": "%s",
					"user": {"login": "alice"}
				}
			]`, nowRFC)

		case strings.HasPrefix(r.URL.Path, "/hf/models"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `[
				{
					"id": "honk/flash4-demo",
					"author": "honk",
					"likes": 88,
					"downloads": 5000,
					"lastModified": "%s",
					"tags": ["attention"]
				}
			]`, nowRFC)

		case strings.HasPrefix(r.URL.Path, "/reddit"):
			// Simulate 429 rate-limited source: must be skipped cleanly!
			w.WriteHeader(http.StatusTooManyRequests)

		case strings.HasPrefix(r.URL.Path, "/lobsters/newest.json"):
			// Simulate CAPTCHA challenge: must be classified as blocked and skipped cleanly!
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><body>Just a moment... cf-browser-verification</body></html>`))

		case strings.HasPrefix(r.URL.Path, "/arxiv"):
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>http://arxiv.org/abs/2501.12345v2</id>
    <title>FlashAttention-4: Hardware-Aware Tiling</title>
    <summary>We present FlashAttention-4 with async warp-group pipelining.</summary>
    <published>%s</published>
    <author><name>Tri Dao</name></author>
    <link rel="alternate" href="https://arxiv.org/abs/2501.12345v2"/>
    <category term="cs.LG"/>
  </entry>
</feed>`, nowRFC)

		case strings.HasPrefix(r.URL.Path, "/openalex"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"id": "https://openalex.org/W12345",
						"doi": "https://doi.org/10.48550/arXiv.2501.12345",
						"title": "FlashAttention-4: Hardware-Aware Tiling",
						"publication_date": "2026-12-19",
						"cited_by_count": 42,
						"authorships": [{"author": {"display_name": "Tri Dao"}}]
					}
				]
			}`))

		case strings.HasPrefix(r.URL.Path, "/feed.xml"):
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item>
    <title>Weekly Systems Digest: FlashAttention-4</title>
    <link>https://systems.example.com/digest-42?utm_source=rss</link>
    <pubDate>Sat, 19 Dec 2026 10:00:00 GMT</pubDate>
    <description>Deep dive into FlashAttention-4 tiling</description>
  </item>
</channel></rss>`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ep := PulseEndpoints{
		HNAlgolia:      srv.URL + "/hn",
		GitHubAPI:      srv.URL + "/gh",
		HuggingFaceAPI: srv.URL + "/hf",
		ArcticShiftAPI: srv.URL + "/reddit",
		LobstersBase:   srv.URL + "/lobsters",
		ArxivAPI:       srv.URL + "/arxiv",
		OpenAlexAPI:    srv.URL + "/openalex",
	}

	// 1. Full concurrent search across all sources.
	var out bytes.Buffer
	code := runPulseWithConfig([]string{
		"--query", "FlashAttention-4",
		"--sources", "hn,github,github_prs,hf,reddit,lobsters,arxiv,openalex,rss",
		"--repo", "Honkware/flash-attn-go",
		"--rss", srv.URL + "/feed.xml",
		"--days", "14",
		"--limit", "10",
		"--json",
	}, ep, srv.Client(), &out, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("pulse search exit code = %d, want 0", code)
	}

	var resp struct {
		OK       bool           `json:"ok"`
		Sources  []SourceBatch  `json:"sources"`
		Clusters []PulseCluster `json:"clusters"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal pulse JSON: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected ok=true")
	}

	statusBySrc := make(map[string]string)
	for _, s := range resp.Sources {
		statusBySrc[s.Source] = s.Status
	}
	if statusBySrc["reddit"] != "rate_limited" {
		t.Errorf("expected reddit status=rate_limited, got %q", statusBySrc["reddit"])
	}
	if statusBySrc["lobsters"] != "blocked" {
		t.Errorf("expected lobsters status=blocked, got %q", statusBySrc["lobsters"])
	}
	if statusBySrc["hn"] != "ok" || statusBySrc["arxiv"] != "ok" || statusBySrc["openalex"] != "ok" {
		t.Errorf("expected hn/arxiv/openalex ok, got %+v", statusBySrc)
	}

	// HN, arXiv, and OpenAlex all point to arxiv:2501.12345 and should merge into the top cluster!
	if len(resp.Clusters) == 0 {
		t.Fatalf("expected non-empty clusters")
	}
	top := resp.Clusters[0]
	if top.CanonicalKey != "arxiv:2501.12345" {
		t.Errorf("expected top cluster canonical_key=arxiv:2501.12345, got %q", top.CanonicalKey)
	}
	if len(top.Sources) != 3 {
		t.Errorf("expected 3 corroborated sources on arxiv:2501.12345, got %v", top.Sources)
	}

	// 2. Test inspect subcommand for gh-prs, arxiv, cites, hf, rss.
	inspectCases := [][]string{
		{"inspect", "gh-prs", "Honkware/flash-attn-go", "--json"},
		{"inspect", "arxiv", "2501.12345", "--json"},
		{"inspect", "cites", "FlashAttention-4", "--json"},
		{"inspect", "hf", "flash4", "--json"},
		{"inspect", "rss", srv.URL + "/feed.xml", "--json"},
	}
	for _, args := range inspectCases {
		var iOut bytes.Buffer
		c := runPulseWithConfig(args, ep, srv.Client(), &iOut, &bytes.Buffer{})
		if c != 0 {
			t.Errorf("pulse %v exit code = %d, want 0", args, c)
		}
		var iResp struct {
			OK    bool `json:"ok"`
			Count int  `json:"count"`
		}
		if err := json.Unmarshal(iOut.Bytes(), &iResp); err != nil || !iResp.OK || iResp.Count == 0 {
			t.Errorf("pulse %v unexpected response: err=%v resp=%+v", args, err, iResp)
		}
	}
}
