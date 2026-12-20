package intel

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

const (
	pulseUserAgent   = "social-pulse/0.3 (+https://github.com/Honkware/lilskil)"
	pulseHTTPTimeout = 10 * time.Second
)

var (
	trackingParams = map[string]struct{}{
		"ref": {}, "ref_src": {}, "source": {}, "fbclid": {}, "gclid": {},
		"mc_cid": {}, "mc_eid": {}, "si": {}, "s": {}, "t": {}, "feature": {}, "igshid": {},
	}
	ghReservedRoots = map[string]struct{}{
		"about": {}, "collections": {}, "enterprise": {}, "events": {}, "explore": {},
		"features": {}, "login": {}, "marketplace": {}, "orgs": {}, "pricing": {},
		"search": {}, "security": {}, "settings": {}, "signup": {}, "solutions": {},
		"sponsors": {}, "topics": {}, "trending": {},
	}
	badgeMap = map[string]string{
		"hn":         "HN",
		"github":     "GH",
		"github_prs": "GH-PR",
		"hf":         "HF",
		"arxiv":      "arXiv",
		"openalex":   "OA",
		"lobsters":   "Lobsters",
		"reddit":     "Reddit",
		"rss":        "RSS",
		"knitter":    "X",
	}

	arxivPathRe    = regexp.MustCompile(`(?i)^/(?:abs|pdf|html|e-print)/([0-9]{4}\.[0-9]{4,5}|[a-z-]+/[0-9]{7})(?:v\d+)?(?:\.pdf)?$`)
	doiArxivPathRe = regexp.MustCompile(`(?i)^/10\.48550/arxiv\.([0-9]{4}\.[0-9]{4,5}|[a-z-]+/[0-9]{7})(?:v\d+)?/?$`)
	hfPaperPathRe  = regexp.MustCompile(`(?i)^/papers/([0-9]{4}\.[0-9]{4,5})(?:v\d+)?/?$`)
	ghItemPathRe   = regexp.MustCompile(`(?i)^/([^/]+)/([^/]+)/(pull|issues)/([0-9]+)(?:/.*)?$`)
	xStatusPathRe  = regexp.MustCompile(`^/([A-Za-z0-9_]+)/status/([0-9]+)`)
	wordTokenRe    = regexp.MustCompile(`[a-z0-9][a-z0-9._-]*`)
	multiSlashRe   = regexp.MustCompile(`/+`)
)

// EvidenceItem represents a single normalized item from one upstream source.
type EvidenceItem struct {
	Source        string   `json:"source"`
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	DiscussionURL string   `json:"discussion_url,omitempty"`
	Author        string   `json:"author,omitempty"`
	PublishedUnix int64    `json:"published_unix,omitempty"`
	Engagement    float64  `json:"engagement"`
	Snippet       string   `json:"snippet,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	LocalImages   []string `json:"local_images,omitempty"`
}

// SourceBatch captures the per-source fetch result and health status.
type SourceBatch struct {
	Source    string         `json:"source"`
	Status    string         `json:"status"` // "ok", "blocked", "rate_limited", "error", "skipped"
	Items     []EvidenceItem `json:"items,omitempty"`
	Count     int            `json:"count"`
	ElapsedMs int64          `json:"elapsed_ms"`
	Error     string         `json:"error,omitempty"`
}

// PulseCluster groups deduplicated evidence items referring to the same canonical target.
type PulseCluster struct {
	CanonicalKey  string         `json:"canonical_key"`
	CanonicalURL  string         `json:"canonical_url"`
	Title         string         `json:"title"`
	Snippet       string         `json:"snippet,omitempty"`
	Badges        []string       `json:"badges"`
	Sources       []string       `json:"sources"`
	AgeDays       float64        `json:"age_days"`
	Engagement    float64        `json:"engagement"`
	Relevance     float64        `json:"relevance"`
	Corroboration float64        `json:"corroboration"`
	Score         float64        `json:"score"`
	EvidenceURLs  []string       `json:"evidence_urls"`
	LocalImages   []string       `json:"local_images,omitempty"`
	Items         []EvidenceItem `json:"items,omitempty"`
}

// PulseEndpoints holds base URLs for upstream APIs (overridable in tests).
type PulseEndpoints struct {
	HNAlgolia       string
	GitHubAPI       string
	HuggingFaceAPI  string
	ArcticShiftAPI  string
	LobstersBase    string
	ArxivAPI        string
	OpenAlexAPI     string
	KnitterInstance []string
}

func defaultPulseEndpoints() PulseEndpoints {
	return PulseEndpoints{
		HNAlgolia:      "https://hn.algolia.com/api/v1/search_by_date",
		GitHubAPI:      "https://api.github.com",
		HuggingFaceAPI: "https://huggingface.co/api",
		ArcticShiftAPI: "https://arctic-shift.photon-reddit.com/api/posts/search",
		LobstersBase:   "https://lobste.rs",
		ArxivAPI:       "https://export.arxiv.org/api/query",
		OpenAlexAPI:    "https://api.openalex.org/works",
	}
}

// PulseOptions configures a search or inspect execution.
type PulseOptions struct {
	Query          string
	Sources        []string
	KnitterHandles []string
	PullImages     bool
	ImagesDir      string
	Subreddits     []string
	Repo           string
	RSSFeeds       []string
	Days           int
	Limit          int
	Format         string
	Endpoints      PulseEndpoints
	HTTPClient     *http.Client
	Out            io.Writer
	ErrOut         io.Writer
}

// RunPulse is the exported CLI entrypoint for multi-source social/technical intelligence.
func RunPulse(args []string) int {
	return runPulseWithConfig(args, defaultPulseEndpoints(), nil, os.Stdout, os.Stderr)
}

func runPulseWithConfig(args []string, ep PulseEndpoints, client *http.Client, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "inspect" {
		return runPulseInspect(args[1:], ep, client, stdout, stderr)
	}

	fs := flag.NewFlagSet("pulse", flag.ContinueOnError)
	fs.SetOutput(stderr)

	query := fs.String("query", "", "Search query")
	sourcesCSV := fs.String("sources", "auto", "Comma-separated sources or 'auto' or 'all'")
	knitterHandlesCSV := fs.String("knitter-handles", "", "Comma-separated X/Nitter handles")
	pullImages := fs.Bool("pull-images", false, "Download images from Knitter posts")
	subredditsCSV := fs.String("subreddits", "", "Comma-separated subreddits")
	repo := fs.String("repo", "", "GitHub repository (owner/repo) for PR tracking")
	rssCSV := fs.String("rss", "", "Comma-separated RSS/Atom feed URLs")
	days := fs.Int("days", 14, "Lookback window in days")
	limit := fs.Int("limit", 20, "Maximum ranked clusters to return")
	format := fs.String("format", "md", "Output format: md, text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	effQuery := strings.TrimSpace(*query)
	if effQuery == "" && fs.NArg() > 0 {
		effQuery = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}

	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}

	opts := PulseOptions{
		Query:          effQuery,
		Sources:        splitCSV(*sourcesCSV),
		KnitterHandles: splitCSV(*knitterHandlesCSV),
		PullImages:     *pullImages,
		Subreddits:     splitCSV(*subredditsCSV),
		Repo:           strings.TrimSpace(*repo),
		RSSFeeds:       splitCSV(*rssCSV),
		Days:           *days,
		Limit:          *limit,
		Format:         effFormat,
		Endpoints:      ep,
		HTTPClient:     client,
		Out:            stdout,
		ErrOut:         stderr,
	}

	if opts.Query == "" && len(opts.KnitterHandles) == 0 && opts.Repo == "" && len(opts.RSSFeeds) == 0 {
		fmt.Fprintf(stderr, "pulse: provide --query (or --knitter-handles / --repo / --rss), or use 'pulse inspect <kind> <target>'\n")
		return 2
	}

	return ExecutePulseSearch(context.Background(), opts)
}

func runPulseInspect(args []string, ep PulseEndpoints, client *http.Client, stdout, stderr io.Writer) int {
	// Support flags both before and after `<kind> <target>`.
	var flagArgs, posArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
			if !strings.Contains(a, "=") && a != "--json" && a != "-json" && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			posArgs = append(posArgs, a)
		}
	}

	fs := flag.NewFlagSet("pulse inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	limit := fs.Int("limit", 20, "Maximum items to return")
	days := fs.Int("days", 30, "Lookback window in days")
	format := fs.String("format", "md", "Output format: md, text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if len(posArgs) < 2 {
		fmt.Fprintf(stderr, "pulse inspect: usage: pulse inspect <gh-prs|arxiv|cites|hf|reddit|rss> <target>\n")
		return 2
	}

	kind := strings.ToLower(strings.TrimSpace(posArgs[0]))
	target := strings.TrimSpace(strings.Join(posArgs[1:], " "))
	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}
	if *limit <= 0 {
		*limit = 20
	}
	if *days <= 0 {
		*days = 30
	}
	if client == nil {
		client = &http.Client{Timeout: pulseHTTPTimeout}
	}

	ctx := context.Background()
	var batch SourceBatch
	switch kind {
	case "gh-prs":
		batch = fetchGitHubPRs(ctx, client, ep.GitHubAPI, target, *limit)
	case "arxiv":
		batch = fetchArxivInspect(ctx, client, ep.ArxivAPI, target, *limit)
	case "cites":
		batch = fetchOpenAlex(ctx, client, ep.OpenAlexAPI, target, *limit)
	case "hf":
		batch = fetchHuggingFace(ctx, client, ep.HuggingFaceAPI, target, *limit)
	case "reddit":
		batch = fetchRedditArcticShift(ctx, client, ep.ArcticShiftAPI, "", []string{strings.TrimPrefix(target, "r/")}, *days, *limit)
	case "rss":
		batch = fetchRSSFeeds(ctx, client, []string{target}, *limit)
	default:
		fmt.Fprintf(stderr, "pulse inspect: unknown kind %q (supported: gh-prs, arxiv, cites, hf, reddit, rss)\n", kind)
		return 2
	}

	clusters := clusterAndRank([]SourceBatch{batch}, target, *days, *limit)
	emitPulseOutput(stdout, "inspect:"+kind, target, []SourceBatch{batch}, clusters, effFormat)
	return 0
}

// ExecutePulseSearch runs concurrent multi-source search, deduplication, and ranking.
func ExecutePulseSearch(ctx context.Context, opts PulseOptions) int {
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.ErrOut == nil {
		opts.ErrOut = os.Stderr
	}
	if opts.Days <= 0 {
		opts.Days = 14
	}
	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	if opts.Format == "" {
		opts.Format = "md"
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: pulseHTTPTimeout}
	}
	if opts.Endpoints.HNAlgolia == "" {
		opts.Endpoints = defaultPulseEndpoints()
	}

	sources := resolvePulseSources(opts)
	batches := make([]SourceBatch, len(sources))

	var wg sync.WaitGroup
	for idx, src := range sources {
		wg.Add(1)
		go func(i int, source string) {
			defer wg.Done()
			batches[i] = fetchPulseSource(ctx, client, source, opts)
		}(idx, src)
	}
	wg.Wait()

	clusters := clusterAndRank(batches, opts.Query, opts.Days, opts.Limit)
	emitPulseOutput(opts.Out, "search", opts.Query, batches, clusters, opts.Format)
	return 0
}

func resolvePulseSources(opts PulseOptions) []string {
	var raw []string
	if len(opts.Sources) == 0 || (len(opts.Sources) == 1 && strings.EqualFold(opts.Sources[0], "auto")) {
		raw = []string{"hn", "github", "hf", "reddit", "lobsters", "arxiv"}
		if len(opts.KnitterHandles) > 0 {
			raw = append(raw, "knitter")
		}
		if opts.Repo != "" {
			raw = append(raw, "github_prs")
		}
		if len(opts.RSSFeeds) > 0 {
			raw = append(raw, "rss")
		}
	} else if len(opts.Sources) == 1 && strings.EqualFold(opts.Sources[0], "all") {
		raw = []string{"hn", "github", "github_prs", "hf", "reddit", "lobsters", "arxiv", "openalex", "rss", "knitter"}
	} else {
		raw = opts.Sources
	}

	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		low := strings.ToLower(strings.TrimSpace(s))
		if low == "" {
			continue
		}
		if _, dup := seen[low]; dup {
			continue
		}
		seen[low] = struct{}{}
		out = append(out, low)
	}
	return out
}

func fetchPulseSource(ctx context.Context, client *http.Client, source string, opts PulseOptions) SourceBatch {
	ep := opts.Endpoints
	switch source {
	case "hn":
		return fetchHN(ctx, client, ep.HNAlgolia, opts.Query, opts.Days, opts.Limit)
	case "github":
		return fetchGitHubRepos(ctx, client, ep.GitHubAPI, opts.Query, opts.Limit)
	case "github_prs", "gh-prs":
		if opts.Repo == "" {
			return SourceBatch{Source: "github_prs", Status: "skipped", Error: "no --repo provided"}
		}
		return fetchGitHubPRs(ctx, client, ep.GitHubAPI, opts.Repo, opts.Limit)
	case "hf":
		return fetchHuggingFace(ctx, client, ep.HuggingFaceAPI, opts.Query, opts.Limit)
	case "reddit":
		return fetchRedditArcticShift(ctx, client, ep.ArcticShiftAPI, opts.Query, opts.Subreddits, opts.Days, opts.Limit)
	case "lobsters":
		return fetchLobsters(ctx, client, ep.LobstersBase, opts.Query, opts.Limit)
	case "arxiv":
		return fetchArxiv(ctx, client, ep.ArxivAPI, opts.Query, opts.Limit)
	case "openalex":
		return fetchOpenAlex(ctx, client, ep.OpenAlexAPI, opts.Query, opts.Limit)
	case "rss":
		if len(opts.RSSFeeds) == 0 {
			return SourceBatch{Source: "rss", Status: "skipped", Error: "no --rss feeds provided"}
		}
		return fetchRSSFeeds(ctx, client, opts.RSSFeeds, opts.Limit)
	case "knitter":
		return fetchPulseKnitter(ctx, client, opts)
	default:
		return SourceBatch{Source: source, Status: "skipped", Error: "unknown source"}
	}
}

func pulseHTTPGet(ctx context.Context, client *http.Client, targetURL string, headers map[string]string) ([]byte, int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, pulseHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", pulseUserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return body, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if readErr != nil {
		return nil, resp.StatusCode, readErr
	}
	if looksLikeChallenge(body) {
		return nil, http.StatusForbidden, errors.New("challenge/captcha detected")
	}
	return body, resp.StatusCode, nil
}

func classifyHTTPError(status int, err error) string {
	if status == http.StatusTooManyRequests {
		return "rate_limited"
	}
	if status == http.StatusForbidden || status == http.StatusServiceUnavailable {
		return "blocked"
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "challenge") {
		return "blocked"
	}
	return "error"
}

// --- Source Fetchers ---

func fetchHN(ctx context.Context, client *http.Client, baseURL, query string, days, limit int) SourceBatch {
	start := time.Now()
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
	q := url.Values{}
	q.Set("query", query)
	q.Set("tags", "story")
	q.Set("hitsPerPage", strconv.Itoa(max(limit, 20)))
	q.Set("numericFilters", fmt.Sprintf("created_at_i>%d", since))

	body, status, err := pulseHTTPGet(ctx, client, baseURL+"?"+q.Encode(), map[string]string{"Accept": "application/json"})
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "hn", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var resp struct {
		Hits []struct {
			ObjectID    string `json:"objectID"`
			Title       string `json:"title"`
			URL         string `json:"url"`
			Author      string `json:"author"`
			Points      int    `json:"points"`
			NumComments int    `json:"num_comments"`
			CreatedAtI  int64  `json:"created_at_i"`
			StoryText   string `json:"story_text"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return SourceBatch{Source: "hn", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(resp.Hits))
	for _, h := range resp.Hits {
		discURL := "https://news.ycombinator.com/item?id=" + h.ObjectID
		itemURL := strings.TrimSpace(h.URL)
		if itemURL == "" {
			itemURL = discURL
		}
		items = append(items, EvidenceItem{
			Source:        "hn",
			Title:         strings.TrimSpace(h.Title),
			URL:           itemURL,
			DiscussionURL: discURL,
			Author:        h.Author,
			PublishedUnix: h.CreatedAtI,
			Engagement:    float64(h.Points) + 0.5*float64(h.NumComments),
			Snippet:       truncateClean(h.StoryText, 240),
		})
	}
	return SourceBatch{Source: "hn", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchGitHubRepos(ctx context.Context, client *http.Client, apiBase, query string, limit int) SourceBatch {
	start := time.Now()
	q := url.Values{}
	q.Set("q", query)
	q.Set("sort", "updated")
	q.Set("order", "desc")
	q.Set("per_page", strconv.Itoa(min(max(limit, 10), 30)))

	hdrs := map[string]string{"Accept": "application/vnd.github+json"}
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		hdrs["Authorization"] = "Bearer " + tok
	}

	body, status, err := pulseHTTPGet(ctx, client, strings.TrimRight(apiBase, "/")+"/search/repositories?"+q.Encode(), hdrs)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "github", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var resp struct {
		Items []struct {
			FullName        string   `json:"full_name"`
			HTMLURL         string   `json:"html_url"`
			Description     string   `json:"description"`
			StargazersCount int      `json:"stargazers_count"`
			ForksCount      int      `json:"forks_count"`
			UpdatedAt       string   `json:"updated_at"`
			Topics          []string `json:"topics"`
			Owner           struct {
				Login string `json:"login"`
			} `json:"owner"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return SourceBatch{Source: "github", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(resp.Items))
	for _, r := range resp.Items {
		items = append(items, EvidenceItem{
			Source:        "github",
			Title:         r.FullName,
			URL:           r.HTMLURL,
			DiscussionURL: r.HTMLURL,
			Author:        r.Owner.Login,
			PublishedUnix: parseFlexibleTime(r.UpdatedAt),
			Engagement:    float64(r.StargazersCount) + 0.5*float64(r.ForksCount),
			Snippet:       truncateClean(r.Description, 240),
			Tags:          r.Topics,
		})
	}
	return SourceBatch{Source: "github", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchGitHubPRs(ctx context.Context, client *http.Client, apiBase, repo string, limit int) SourceBatch {
	start := time.Now()
	cleanRepo := strings.Trim(strings.TrimSpace(repo), "/")
	parts := strings.Split(cleanRepo, "/")
	if len(parts) != 2 {
		return SourceBatch{Source: "github_prs", Status: "error", Error: "repo must be owner/repo"}
	}
	q := url.Values{}
	q.Set("state", "all")
	q.Set("sort", "updated")
	q.Set("direction", "desc")
	q.Set("per_page", strconv.Itoa(min(max(limit, 10), 30)))

	hdrs := map[string]string{"Accept": "application/vnd.github+json"}
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		hdrs["Authorization"] = "Bearer " + tok
	}

	u := fmt.Sprintf("%s/repos/%s/%s/pulls?%s", strings.TrimRight(apiBase, "/"), url.PathEscape(parts[0]), url.PathEscape(parts[1]), q.Encode())
	body, status, err := pulseHTTPGet(ctx, client, u, hdrs)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "github_prs", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var prs []struct {
		Number    int    `json:"number"`
		Title     string `json:"title"`
		HTMLURL   string `json:"html_url"`
		State     string `json:"state"`
		Body      string `json:"body"`
		UpdatedAt string `json:"updated_at"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &prs); err != nil {
		return SourceBatch{Source: "github_prs", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(prs))
	for _, pr := range prs {
		items = append(items, EvidenceItem{
			Source:        "github_prs",
			Title:         fmt.Sprintf("%s#%d [%s]: %s", cleanRepo, pr.Number, pr.State, pr.Title),
			URL:           pr.HTMLURL,
			DiscussionURL: pr.HTMLURL,
			Author:        pr.User.Login,
			PublishedUnix: parseFlexibleTime(pr.UpdatedAt),
			Engagement:    10,
			Snippet:       truncateClean(pr.Body, 240),
			Tags:          []string{pr.State},
		})
	}
	return SourceBatch{Source: "github_prs", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchHuggingFace(ctx context.Context, client *http.Client, apiBase, query string, limit int) SourceBatch {
	start := time.Now()
	q := url.Values{}
	q.Set("search", query)
	q.Set("sort", "likes")
	q.Set("direction", "-1")
	q.Set("limit", strconv.Itoa(min(max(limit, 10), 30)))

	u := strings.TrimRight(apiBase, "/") + "/models?" + q.Encode()
	body, status, err := pulseHTTPGet(ctx, client, u, map[string]string{"Accept": "application/json"})
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "hf", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var models []struct {
		ID           string   `json:"id"`
		ModelID      string   `json:"modelId"`
		Author       string   `json:"author"`
		Likes        int      `json:"likes"`
		Downloads    int      `json:"downloads"`
		LastModified string   `json:"lastModified"`
		Tags         []string `json:"tags"`
	}
	if err := json.Unmarshal(body, &models); err != nil {
		return SourceBatch{Source: "hf", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(models))
	for _, m := range models {
		id := m.ID
		if id == "" {
			id = m.ModelID
		}
		if id == "" {
			continue
		}
		modelURL := "https://huggingface.co/" + id
		items = append(items, EvidenceItem{
			Source:        "hf",
			Title:         id,
			URL:           modelURL,
			DiscussionURL: modelURL,
			Author:        m.Author,
			PublishedUnix: parseFlexibleTime(m.LastModified),
			Engagement:    float64(m.Likes) + math.Log1p(float64(max(m.Downloads, 0))),
			Snippet:       fmt.Sprintf("HF model (%d likes, %d downloads)", m.Likes, m.Downloads),
			Tags:          m.Tags,
		})
	}
	return SourceBatch{Source: "hf", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchRedditArcticShift(ctx context.Context, client *http.Client, baseURL, query string, subreddits []string, days, limit int) SourceBatch {
	start := time.Now()
	q := url.Values{}
	if query != "" {
		q.Set("query", query)
	}
	if len(subreddits) > 0 {
		q.Set("subreddit", strings.TrimPrefix(subreddits[0], "r/"))
	}
	q.Set("limit", strconv.Itoa(min(max(limit, 15), 50)))
	after := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
	q.Set("after", strconv.FormatInt(after, 10))

	body, status, err := pulseHTTPGet(ctx, client, baseURL+"?"+q.Encode(), map[string]string{"Accept": "application/json"})
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "reddit", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var resp struct {
		Data []struct {
			ID          string  `json:"id"`
			Subreddit   string  `json:"subreddit"`
			Title       string  `json:"title"`
			URL         string  `json:"url"`
			Permalink   string  `json:"permalink"`
			Author      string  `json:"author"`
			Score       int     `json:"score"`
			NumComments int     `json:"num_comments"`
			CreatedUTC  float64 `json:"created_utc"`
			Selftext    string  `json:"selftext"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return SourceBatch{Source: "reddit", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(resp.Data))
	for _, p := range resp.Data {
		discURL := p.Permalink
		if strings.HasPrefix(discURL, "/") {
			discURL = "https://www.reddit.com" + discURL
		}
		itemURL := strings.TrimSpace(p.URL)
		if itemURL == "" {
			itemURL = discURL
		}
		items = append(items, EvidenceItem{
			Source:        "reddit",
			Title:         strings.TrimSpace(p.Title),
			URL:           itemURL,
			DiscussionURL: discURL,
			Author:        p.Author,
			PublishedUnix: int64(p.CreatedUTC),
			Engagement:    float64(p.Score) + 0.5*float64(p.NumComments),
			Snippet:       truncateClean(p.Selftext, 240),
			Tags:          []string{"r/" + p.Subreddit},
		})
	}
	return SourceBatch{Source: "reddit", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchLobsters(ctx context.Context, client *http.Client, baseURL, query string, limit int) SourceBatch {
	start := time.Now()
	u := strings.TrimRight(baseURL, "/") + "/newest.json"
	body, status, err := pulseHTTPGet(ctx, client, u, map[string]string{"Accept": "application/json"})
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "lobsters", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var stories []struct {
		ShortID      string   `json:"short_id"`
		Title        string   `json:"title"`
		URL          string   `json:"url"`
		CommentsURL  string   `json:"comments_url"`
		Submitter    string   `json:"submitter_user"`
		Score        int      `json:"score"`
		CommentCount int      `json:"comment_count"`
		CreatedAt    string   `json:"created_at"`
		Description  string   `json:"description"`
		Tags         []string `json:"tags"`
	}
	if err := json.Unmarshal(body, &stories); err != nil {
		return SourceBatch{Source: "lobsters", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	qTokens := tokenize(query)
	items := make([]EvidenceItem, 0, min(len(stories), limit))
	for _, s := range stories {
		if len(qTokens) > 0 {
			hay := strings.ToLower(s.Title + " " + s.Description + " " + strings.Join(s.Tags, " "))
			matched := false
			for _, tok := range qTokens {
				if strings.Contains(hay, tok) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		itemURL := strings.TrimSpace(s.URL)
		if itemURL == "" {
			itemURL = s.CommentsURL
		}
		items = append(items, EvidenceItem{
			Source:        "lobsters",
			Title:         strings.TrimSpace(s.Title),
			URL:           itemURL,
			DiscussionURL: s.CommentsURL,
			Author:        s.Submitter,
			PublishedUnix: parseFlexibleTime(s.CreatedAt),
			Engagement:    float64(s.Score) + 0.5*float64(s.CommentCount),
			Snippet:       truncateClean(s.Description, 240),
			Tags:          s.Tags,
		})
		if len(items) >= limit {
			break
		}
	}
	return SourceBatch{Source: "lobsters", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

type atomFeed struct {
	Entries []struct {
		ID        string `xml:"id"`
		Title     string `xml:"title"`
		Summary   string `xml:"summary"`
		Content   string `xml:"content"`
		Published string `xml:"published"`
		Updated   string `xml:"updated"`
		Authors   []struct {
			Name string `xml:"name"`
		} `xml:"author"`
		Links []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
		Categories []struct {
			Term string `xml:"term,attr"`
		} `xml:"category"`
	} `xml:"entry"`
}

func fetchArxiv(ctx context.Context, client *http.Client, apiBase, query string, limit int) SourceBatch {
	return fetchArxivInternal(ctx, client, apiBase, "all:"+query, "", limit)
}

func fetchArxivInspect(ctx context.Context, client *http.Client, apiBase, target string, limit int) SourceBatch {
	clean := strings.TrimSpace(target)
	if regexp.MustCompile(`^[0-9]{4}\.[0-9]{4,5}(v\d+)?$`).MatchString(clean) {
		return fetchArxivInternal(ctx, client, apiBase, "", clean, limit)
	}
	return fetchArxivInternal(ctx, client, apiBase, "all:"+clean, "", limit)
}

func fetchArxivInternal(ctx context.Context, client *http.Client, apiBase, searchQuery, idList string, limit int) SourceBatch {
	start := time.Now()
	q := url.Values{}
	if idList != "" {
		q.Set("id_list", idList)
	} else {
		q.Set("search_query", searchQuery)
		q.Set("sortBy", "submittedDate")
		q.Set("sortOrder", "descending")
	}
	q.Set("max_results", strconv.Itoa(min(max(limit, 10), 30)))

	body, status, err := pulseHTTPGet(ctx, client, apiBase+"?"+q.Encode(), map[string]string{"Accept": "application/atom+xml"})
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "arxiv", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var feed atomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return SourceBatch{Source: "arxiv", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		link := strings.TrimSpace(e.ID)
		for _, l := range e.Links {
			if l.Rel == "alternate" && l.Href != "" {
				link = l.Href
				break
			}
		}
		authors := make([]string, 0, len(e.Authors))
		for _, a := range e.Authors {
			if name := strings.TrimSpace(a.Name); name != "" {
				authors = append(authors, name)
			}
		}
		tags := make([]string, 0, len(e.Categories))
		for _, c := range e.Categories {
			if c.Term != "" {
				tags = append(tags, c.Term)
			}
		}
		pub := e.Published
		if pub == "" {
			pub = e.Updated
		}
		items = append(items, EvidenceItem{
			Source:        "arxiv",
			Title:         cleanWhitespace(e.Title),
			URL:           link,
			DiscussionURL: link,
			Author:        strings.Join(authors, ", "),
			PublishedUnix: parseFlexibleTime(pub),
			Engagement:    5,
			Snippet:       truncateClean(e.Summary, 260),
			Tags:          tags,
		})
	}
	return SourceBatch{Source: "arxiv", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchOpenAlex(ctx context.Context, client *http.Client, apiBase, query string, limit int) SourceBatch {
	start := time.Now()
	q := url.Values{}
	q.Set("search", query)
	q.Set("per-page", strconv.Itoa(min(max(limit, 10), 25)))
	q.Set("sort", "cited_by_count:desc")

	body, status, err := pulseHTTPGet(ctx, client, apiBase+"?"+q.Encode(), map[string]string{"Accept": "application/json"})
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return SourceBatch{Source: "openalex", Status: classifyHTTPError(status, err), ElapsedMs: elapsed, Error: err.Error()}
	}

	var resp struct {
		Results []struct {
			ID              string `json:"id"`
			DOI             string `json:"doi"`
			Title           string `json:"title"`
			DisplayName     string `json:"display_name"`
			PublicationDate string `json:"publication_date"`
			CitedByCount    int    `json:"cited_by_count"`
			Authorships     []struct {
				Author struct {
					DisplayName string `json:"display_name"`
				} `json:"author"`
			} `json:"authorships"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return SourceBatch{Source: "openalex", Status: "error", ElapsedMs: elapsed, Error: err.Error()}
	}

	items := make([]EvidenceItem, 0, len(resp.Results))
	for _, w := range resp.Results {
		title := w.Title
		if title == "" {
			title = w.DisplayName
		}
		link := w.DOI
		if link == "" {
			link = w.ID
		}
		authors := make([]string, 0, min(len(w.Authorships), 3))
		for _, a := range w.Authorships {
			if a.Author.DisplayName != "" {
				authors = append(authors, a.Author.DisplayName)
				if len(authors) >= 3 {
					break
				}
			}
		}
		items = append(items, EvidenceItem{
			Source:        "openalex",
			Title:         cleanWhitespace(title),
			URL:           link,
			DiscussionURL: w.ID,
			Author:        strings.Join(authors, ", "),
			PublishedUnix: parseFlexibleTime(w.PublicationDate),
			Engagement:    float64(w.CitedByCount),
			Snippet:       fmt.Sprintf("%d citations (%s)", w.CitedByCount, w.PublicationDate),
		})
	}
	return SourceBatch{Source: "openalex", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func fetchRSSFeeds(ctx context.Context, client *http.Client, feeds []string, limit int) SourceBatch {
	start := time.Now()
	var items []EvidenceItem
	var lastErr string
	blocked := false

	for _, feedURL := range feeds {
		body, status, err := pulseHTTPGet(ctx, client, feedURL, map[string]string{"Accept": "application/rss+xml, application/atom+xml, application/xml, text/xml"})
		if err != nil {
			if status == http.StatusForbidden || status == http.StatusTooManyRequests {
				blocked = true
			}
			lastErr = err.Error()
			continue
		}
		parsed := parseGenericFeed(body, limit)
		items = append(items, parsed...)
	}

	elapsed := time.Since(start).Milliseconds()
	if len(items) == 0 && lastErr != "" {
		st := "error"
		if blocked {
			st = "blocked"
		}
		return SourceBatch{Source: "rss", Status: st, ElapsedMs: elapsed, Error: lastErr}
	}
	return SourceBatch{Source: "rss", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

func parseGenericFeed(xmlBytes []byte, limit int) []EvidenceItem {
	// Try RSS 2.0 first.
	var rss rssDocument
	if err := xml.Unmarshal(xmlBytes, &rss); err == nil && len(rss.Channel.Items) > 0 {
		out := make([]EvidenceItem, 0, min(len(rss.Channel.Items), limit))
		for _, it := range rss.Channel.Items {
			author := strings.TrimSpace(it.Creator)
			if author == "" {
				author = strings.TrimSpace(it.Author)
			}
			out = append(out, EvidenceItem{
				Source:        "rss",
				Title:         cleanWhitespace(html.UnescapeString(it.Title)),
				URL:           strings.TrimSpace(it.Link),
				DiscussionURL: strings.TrimSpace(it.Link),
				Author:        author,
				PublishedUnix: parseFlexibleTime(it.PubDate),
				Engagement:    2,
				Snippet:       truncateClean(htmlTagRe.ReplaceAllString(html.UnescapeString(it.Description), " "), 240),
			})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
		return out
	}

	// Fallback to Atom 1.0.
	var atom atomFeed
	if err := xml.Unmarshal(xmlBytes, &atom); err == nil && len(atom.Entries) > 0 {
		out := make([]EvidenceItem, 0, min(len(atom.Entries), limit))
		for _, e := range atom.Entries {
			link := strings.TrimSpace(e.ID)
			for _, l := range e.Links {
				if l.Href != "" && (l.Rel == "" || l.Rel == "alternate") {
					link = l.Href
					break
				}
			}
			author := ""
			if len(e.Authors) > 0 {
				author = strings.TrimSpace(e.Authors[0].Name)
			}
			pub := e.Published
			if pub == "" {
				pub = e.Updated
			}
			snip := e.Summary
			if snip == "" {
				snip = e.Content
			}
			out = append(out, EvidenceItem{
				Source:        "rss",
				Title:         cleanWhitespace(html.UnescapeString(e.Title)),
				URL:           link,
				DiscussionURL: link,
				Author:        author,
				PublishedUnix: parseFlexibleTime(pub),
				Engagement:    2,
				Snippet:       truncateClean(htmlTagRe.ReplaceAllString(html.UnescapeString(snip), " "), 240),
			})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
		return out
	}
	return nil
}

func fetchPulseKnitter(ctx context.Context, client *http.Client, opts PulseOptions) SourceBatch {
	start := time.Now()
	if len(opts.KnitterHandles) == 0 {
		return SourceBatch{Source: "knitter", Status: "skipped", Error: "no --knitter-handles provided"}
	}
	insts := resolveKnitterInstances(ctx, client, opts.Endpoints.KnitterInstance, knitterStatusAPI)
	if len(insts) == 0 {
		return SourceBatch{Source: "knitter", Status: "error", ElapsedMs: time.Since(start).Milliseconds(), Error: "no Nitter instances available"}
	}

	posts, warns := fetchKnitterUsers(ctx, client, opts.KnitterHandles, insts, opts.Limit)
	imgDir := opts.ImagesDir
	if opts.PullImages && imgDir == "" {
		imgDir = filepath.Join(os.TempDir(), "lilskil-pulse-images")
	}

	items := make([]EvidenceItem, 0, len(posts))
	for _, p := range posts {
		var localImgs []string
		if opts.PullImages && len(p.Images) > 0 {
			localImgs, _ = downloadImages(ctx, client, p.Images, imgDir)
		}
		items = append(items, EvidenceItem{
			Source:        "knitter",
			Title:         truncateClean(p.Text, 120),
			URL:           p.URL,
			DiscussionURL: p.URL,
			Author:        p.Author,
			PublishedUnix: parseFlexibleTime(p.Published),
			Engagement:    5,
			Snippet:       truncateClean(p.Text, 240),
			LocalImages:   localImgs,
		})
	}
	elapsed := time.Since(start).Milliseconds()
	if len(items) == 0 && len(warns) > 0 {
		return SourceBatch{Source: "knitter", Status: "blocked", ElapsedMs: elapsed, Error: strings.Join(warns, "; ")}
	}
	return SourceBatch{Source: "knitter", Status: "ok", Items: items, Count: len(items), ElapsedMs: elapsed}
}

// --- Canonicalization, Deduplication, Clustering & Ranking ---

// CanonicalizeURL normalizes tracking params, arXiv/DOI/HF papers, GitHub repos/PRs, and X status URLs.
// Returns (canonicalURL, clusterKey).
func CanonicalizeURL(rawURL string) (string, string) {
	cleaned := strings.TrimRight(strings.TrimSpace(rawURL), ".,);]")
	if cleaned == "" {
		return "", ""
	}
	u, err := url.Parse(cleaned)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return cleaned, cleaned
	}

	host := strings.ToLower(u.Host)
	host = strings.TrimPrefix(host, "www.")
	path := multiSlashRe.ReplaceAllString(u.Path, "/")
	if path == "" {
		path = "/"
	}

	if host == "arxiv.org" || host == "export.arxiv.org" || host == "ar5iv.labs.arxiv.org" {
		if m := arxivPathRe.FindStringSubmatch(path); len(m) > 1 {
			aid := strings.ToLower(m[1])
			return "https://arxiv.org/abs/" + aid, "arxiv:" + aid
		}
	}
	if host == "doi.org" || host == "dx.doi.org" {
		if m := doiArxivPathRe.FindStringSubmatch(path); len(m) > 1 {
			aid := strings.ToLower(m[1])
			return "https://arxiv.org/abs/" + aid, "arxiv:" + aid
		}
	}
	if host == "huggingface.co" {
		if m := hfPaperPathRe.FindStringSubmatch(path); len(m) > 1 {
			aid := strings.ToLower(m[1])
			return "https://arxiv.org/abs/" + aid, "arxiv:" + aid
		}
	}

	if host == "github.com" {
		if m := ghItemPathRe.FindStringSubmatch(path); len(m) > 4 {
			owner := strings.ToLower(m[1])
			if _, reserved := ghReservedRoots[owner]; !reserved {
				repo := strings.TrimSuffix(strings.ToLower(m[2]), ".git")
				kind := strings.ToLower(m[3])
				num := m[4]
				return fmt.Sprintf("https://github.com/%s/%s/%s/%s", owner, repo, kind, num),
					fmt.Sprintf("gh:%s/%s#%s", owner, repo, num)
			}
		}
		segs := splitNonEmpty(path, "/")
		if len(segs) >= 2 {
			owner := strings.ToLower(segs[0])
			if _, reserved := ghReservedRoots[owner]; !reserved {
				repo := strings.TrimSuffix(strings.ToLower(segs[1]), ".git")
				return fmt.Sprintf("https://github.com/%s/%s", owner, repo),
					fmt.Sprintf("gh:%s/%s", owner, repo)
			}
		}
	}

	if host == "twitter.com" || host == "mobile.twitter.com" || host == "m.twitter.com" || host == "x.com" || host == "mobile.x.com" {
		if m := xStatusPathRe.FindStringSubmatch(path); len(m) > 2 {
			user := strings.ToLower(m[1])
			sid := m[2]
			return fmt.Sprintf("https://x.com/%s/status/%s", user, sid),
				fmt.Sprintf("x:%s/status/%s", user, sid)
		}
		host = "x.com"
	}

	kept := url.Values{}
	for k, vals := range u.Query() {
		kl := strings.ToLower(k)
		if strings.HasPrefix(kl, "utm_") {
			continue
		}
		if _, drop := trackingParams[kl]; drop {
			continue
		}
		for _, v := range vals {
			if v != "" {
				kept.Add(k, v)
			}
		}
	}
	normPath := strings.TrimRight(path, "/")
	encodedQ := kept.Encode()
	canon := "https://" + host
	if normPath != "" {
		canon += normPath
	}
	if encodedQ != "" {
		canon += "?" + encodedQ
	}
	return canon, canon
}

func clusterAndRank(batches []SourceBatch, query string, days, limit int) []PulseCluster {
	type group struct {
		canonURL string
		items    []EvidenceItem
	}
	groups := make(map[string]*group)

	for _, b := range batches {
		for _, it := range b.Items {
			canonURL, key := CanonicalizeURL(it.URL)
			if key == "" {
				key = strings.ToLower(it.Title)
				canonURL = it.URL
			}
			g, ok := groups[key]
			if !ok {
				g = &group{canonURL: canonURL}
				groups[key] = g
			}
			g.items = append(g.items, it)
		}
	}

	qTokens := tokenize(query)
	now := time.Now().Unix()
	halfLife := math.Max(float64(days)/2.0, 2.0)

	clusters := make([]PulseCluster, 0, len(groups))
	for key, g := range groups {
		var bestTitle, bestSnippet string
		var maxEng float64
		var newestTS int64
		srcSet := make(map[string]struct{})
		evSet := make(map[string]struct{})
		imgSet := make(map[string]struct{})

		for _, it := range g.items {
			srcSet[it.Source] = struct{}{}
			if len(it.Title) > len(bestTitle) {
				bestTitle = it.Title
			}
			if len(it.Snippet) > len(bestSnippet) {
				bestSnippet = it.Snippet
			}
			if it.Engagement > maxEng {
				maxEng = it.Engagement
			}
			if it.PublishedUnix > newestTS {
				newestTS = it.PublishedUnix
			}
			if it.URL != "" {
				evSet[it.URL] = struct{}{}
			}
			if it.DiscussionURL != "" {
				evSet[it.DiscussionURL] = struct{}{}
			}
			for _, img := range it.LocalImages {
				imgSet[img] = struct{}{}
			}
		}

		sources := mapKeysSorted(srcSet)
		badges := make([]string, 0, len(sources))
		for _, s := range sources {
			if b, ok := badgeMap[s]; ok {
				badges = append(badges, b)
			} else {
				badges = append(badges, strings.ToUpper(s))
			}
		}

		ageDays := 0.0
		if newestTS > 0 && now >= newestTS {
			ageDays = float64(now-newestTS) / 86400.0
		} else if newestTS == 0 {
			ageDays = float64(days) / 2.0
		}
		recency := math.Exp(-ageDays / halfLife)

		relevance := computeRelevance(qTokens, bestTitle+" "+bestSnippet)
		engagementScore := math.Log1p(math.Max(maxEng, 0))
		corroboration := 1.0 + 0.35*float64(len(sources)-1)

		score := ((1.0 + 2.5*relevance) * (0.5 + 0.5*recency) * (1.0 + 0.25*engagementScore)) * corroboration

		clusters = append(clusters, PulseCluster{
			CanonicalKey:  key,
			CanonicalURL:  g.canonURL,
			Title:         bestTitle,
			Snippet:       bestSnippet,
			Badges:        badges,
			Sources:       sources,
			AgeDays:       math.Round(ageDays*100) / 100,
			Engagement:    math.Round(maxEng*100) / 100,
			Relevance:     math.Round(relevance*1000) / 1000,
			Corroboration: math.Round(corroboration*100) / 100,
			Score:         math.Round(score*1000) / 1000,
			EvidenceURLs:  mapKeysSorted(evSet),
			LocalImages:   mapKeysSorted(imgSet),
			Items:         g.items,
		})
	}

	sort.SliceStable(clusters, func(i, j int) bool {
		if clusters[i].Score != clusters[j].Score {
			return clusters[i].Score > clusters[j].Score
		}
		return clusters[i].CanonicalKey < clusters[j].CanonicalKey
	})
	if limit > 0 && len(clusters) > limit {
		clusters = clusters[:limit]
	}
	return clusters
}

func computeRelevance(qTokens []string, text string) float64 {
	if len(qTokens) == 0 {
		return 0.5
	}
	low := strings.ToLower(text)
	hits := 0
	for _, tok := range qTokens {
		if strings.Contains(low, tok) {
			hits++
		}
	}
	return float64(hits) / float64(len(qTokens))
}

func emitPulseOutput(w io.Writer, mode, query string, batches []SourceBatch, clusters []PulseCluster, format string) {
	switch format {
	case "json":
		_ = output.WriteJSON(w, map[string]any{ // best-effort: stdout/temp I/O
			"ok":       true,
			"tool":     "pulse",
			"mode":     mode,
			"query":    query,
			"sources":  batches,
			"clusters": clusters,
			"count":    len(clusters),
		})
	case "text":
		fmt.Fprintf(w, "pulse (%s): %q: %d clusters\n", mode, query, len(clusters))
		for _, b := range batches {
			fmt.Fprintf(w, "  source %-10s status=%-12s items=%d (%dms)", b.Source, b.Status, b.Count, b.ElapsedMs)
			if b.Error != "" {
				fmt.Fprintf(w, " err=%s", b.Error)
			}
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w)
		for i, c := range clusters {
			fmt.Fprintf(w, "%d. [%s] %s (score=%.2f, age=%.1fd)\n   %s\n", i+1, strings.Join(c.Badges, "+"), c.Title, c.Score, c.AgeDays, c.CanonicalURL)
			if c.Snippet != "" {
				fmt.Fprintf(w, "   %s\n", c.Snippet)
			}
		}
	default: // md
		fmt.Fprintf(w, "# Pulse (%s): %s\n\n", mode, query)
		fmt.Fprintf(w, "| Source | Status | Items | Latency |\n|---|---|---:|---:|\n")
		for _, b := range batches {
			fmt.Fprintf(w, "| %s | %s | %d | %dms |\n", b.Source, b.Status, b.Count, b.ElapsedMs)
		}
		fmt.Fprintln(w)
		if len(clusters) == 0 {
			fmt.Fprintln(w, "_No results found._")
			return
		}
		for i, c := range clusters {
			fmt.Fprintf(w, "%d. **[%s]** [%s](%s): score `%.2f`, age `%.1fd`\n", i+1, strings.Join(c.Badges, "+"), c.Title, c.CanonicalURL, c.Score, c.AgeDays)
			if c.Snippet != "" {
				fmt.Fprintf(w, "   > %s\n", c.Snippet)
			}
		}
	}
}

// --- Small utilities ---

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func splitNonEmpty(s, sep string) []string {
	var out []string
	for _, p := range strings.Split(s, sep) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func tokenize(s string) []string {
	raw := wordTokenRe.FindAllString(strings.ToLower(s), -1)
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		if tok == "and" || tok == "or" || tok == "not" || len(tok) < 2 {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}
	return out
}

func cleanWhitespace(s string) string {
	return strings.TrimSpace(multiSpaceRe.ReplaceAllString(s, " "))
}

func truncateClean(s string, maxLen int) string {
	clean := cleanWhitespace(s)
	if len(clean) <= maxLen {
		return clean
	}
	return strings.TrimSpace(clean[:maxLen-1]) + "…"
}

func mapKeysSorted(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func parseFlexibleTime(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		time.RFC1123Z,
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		"2006-01-02T15:04:05Z",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix()
		}
	}
	return 0
}
