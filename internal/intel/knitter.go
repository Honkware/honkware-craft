package intel

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

const (
	knitterUserAgent   = "knitter/0.6 (+polite-rss-reader)"
	knitterStatusAPI   = "https://status.d420.de/api/v1/instances"
	knitterHTTPTimeout = 8 * time.Second
	knitterMaxImgBytes = 10 * 1024 * 1024
)

var (
	htmlTagRe    = regexp.MustCompile(`<[^>]+>`)
	htmlImgSrcRe = regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)
	multiSpaceRe = regexp.MustCompile(`\s+`)
	boolTokenRe  = regexp.MustCompile(`\(|\)|"[^"]+"|[^\s()]+`)
)

// KnitterPost represents a single social post fetched from Nitter RSS or loaded from local JSONL archive.
type KnitterPost struct {
	Author      string   `json:"author"`
	Published   string   `json:"published"`
	Text        string   `json:"text"`
	URL         string   `json:"url"`
	Source      string   `json:"source"`
	IsNew       bool     `json:"is_new,omitempty"`
	Images      []string `json:"images,omitempty"`
	LocalImages []string `json:"local_images,omitempty"`
	FirstSeen   int64    `json:"first_seen,omitempty"`
}

// KnitterProbeResult reports health status for a single Nitter instance.
type KnitterProbeResult struct {
	Instance  string `json:"instance"`
	OK        bool   `json:"ok"`
	Status    int    `json:"status,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// KnitterOptions configures a programmatic or CLI knitter run.
type KnitterOptions struct {
	Users        []string
	Instances    []string
	Limit        int
	OnlyNew      bool
	LocalOnly    bool
	ImagesDir    string
	Probe        bool
	Format       string
	Query        string
	ArchivePath  string
	StatusAPIURL string
	HTTPClient   *http.Client
	Out          io.Writer
	ErrOut       io.Writer
}

type repeatableStringFlag []string

func (r *repeatableStringFlag) String() string {
	return strings.Join(*r, ",")
}

func (r *repeatableStringFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			*r = append(*r, p)
		}
	}
	return nil
}

// RunKnitter is the exported CLI entrypoint for the polite Nitter RSS reader.
func RunKnitter(args []string) int {
	return runKnitterWithIO(args, os.Stdout, os.Stderr, nil)
}

func runKnitterWithIO(args []string, stdout, stderr io.Writer, client *http.Client) int {
	fs := flag.NewFlagSet("knitter", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var users repeatableStringFlag
	var instances repeatableStringFlag
	fs.Var(&users, "u", "User handle to fetch (repeatable)")
	fs.Var(&users, "user", "User handle to fetch (repeatable)")
	fs.Var(&instances, "i", "Nitter instance base URL (repeatable)")
	fs.Var(&instances, "instance", "Nitter instance base URL (repeatable)")

	limit := fs.Int("limit", 15, "Maximum posts to return")
	limitShort := fs.Int("n", -1, "Maximum posts to return (shorthand)")
	onlyNew := fs.Bool("new", false, "Only show posts not previously archived")
	localOnly := fs.Bool("local", false, "Search local JSONL archive without network requests")
	imagesDir := fs.String("images", "", "Download post images into directory")
	probe := fs.Bool("probe", false, "Probe instance RSS availability and latency")
	format := fs.String("format", "text", "Output format: text, json")
	jsonFlag := fs.Bool("json", false, "Shortcut for --format json")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	effLimit := *limit
	if *limitShort >= 0 {
		effLimit = *limitShort
	}
	if effLimit <= 0 {
		effLimit = 15
	}
	effFormat := strings.ToLower(strings.TrimSpace(*format))
	if *jsonFlag {
		effFormat = "json"
	}

	query := strings.TrimSpace(strings.Join(fs.Args(), " "))

	opts := KnitterOptions{
		Users:       users,
		Instances:   instances,
		Limit:       effLimit,
		OnlyNew:     *onlyNew,
		LocalOnly:   *localOnly,
		ImagesDir:   *imagesDir,
		Probe:       *probe,
		Format:      effFormat,
		Query:       query,
		ArchivePath: defaultKnitterArchivePath(),
		HTTPClient:  client,
		Out:         stdout,
		ErrOut:      stderr,
	}

	return ExecuteKnitter(context.Background(), opts)
}

// ExecuteKnitter runs knitter with explicit options and context.
func ExecuteKnitter(ctx context.Context, opts KnitterOptions) int {
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.ErrOut == nil {
		opts.ErrOut = os.Stderr
	}
	if opts.Limit <= 0 {
		opts.Limit = 15
	}
	if opts.ArchivePath == "" {
		opts.ArchivePath = defaultKnitterArchivePath()
	}
	if opts.StatusAPIURL == "" {
		opts.StatusAPIURL = knitterStatusAPI
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: knitterHTTPTimeout}
	}

	var expr boolExpr
	if opts.Query != "" {
		parsed, err := parseBoolQuery(opts.Query)
		if err != nil {
			fmt.Fprintf(opts.ErrOut, "knitter: invalid query %q: %v\n", opts.Query, err)
			return 2
		}
		expr = parsed
	}

	if opts.Probe {
		insts := resolveKnitterInstances(ctx, client, opts.Instances, opts.StatusAPIURL)
		if len(insts) == 0 {
			fmt.Fprintf(opts.ErrOut, "knitter: no instances available to probe; pass -i <url> or set KNITTER_INSTANCES\n")
			return 1
		}
		results := probeKnitterInstances(ctx, client, insts)
		if opts.Format == "json" {
			_ = output.WriteJSON(opts.Out, map[string]any{ // best-effort: stdout/temp I/O
				"ok":      true,
				"tool":    "knitter",
				"mode":    "probe",
				"results": results,
			})
		} else {
			for _, r := range results {
				state := "OK"
				if !r.OK {
					state = "FAIL"
				}
				if r.Error != "" {
					fmt.Fprintf(opts.Out, "[%s] %s (%dms): %s\n", state, r.Instance, r.LatencyMs, r.Error)
				} else {
					fmt.Fprintf(opts.Out, "[%s] %s (%dms, HTTP %d)\n", state, r.Instance, r.LatencyMs, r.Status)
				}
			}
		}
		return 0
	}

	archive := newJSONLArchive(opts.ArchivePath)
	var posts []KnitterPost
	var warnings []string

	if opts.LocalOnly {
		loaded, err := archive.LoadAll()
		if err != nil {
			fmt.Fprintf(opts.ErrOut, "knitter: failed to read archive: %v\n", err)
			return 1
		}
		posts = loaded
		if len(opts.Users) > 0 {
			userSet := make(map[string]struct{}, len(opts.Users))
			for _, u := range opts.Users {
				userSet[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(u), "@"))] = struct{}{}
			}
			filtered := make([]KnitterPost, 0, len(posts))
			for _, p := range posts {
				a := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Author), "@"))
				if _, ok := userSet[a]; ok {
					filtered = append(filtered, p)
				}
			}
			posts = filtered
		}
	} else {
		if len(opts.Users) == 0 {
			fmt.Fprintf(opts.ErrOut, "knitter: specify at least one -u/--user handle, or use --local or --probe\n")
			return 2
		}
		insts := resolveKnitterInstances(ctx, client, opts.Instances, opts.StatusAPIURL)
		if len(insts) == 0 {
			fmt.Fprintf(opts.ErrOut, "knitter: no Nitter instances available; pass -i <url> or set KNITTER_INSTANCES\n")
			return 1
		}

		fetched, warns := fetchKnitterUsers(ctx, client, opts.Users, insts, opts.Limit)
		warnings = append(warnings, warns...)

		saved, err := archive.SavePosts(fetched)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("archive save failed: %v", err))
			posts = fetched
		} else {
			posts = saved
		}
	}

	if opts.OnlyNew {
		onlyNewPosts := make([]KnitterPost, 0, len(posts))
		for _, p := range posts {
			if p.IsNew {
				onlyNewPosts = append(onlyNewPosts, p)
			}
		}
		posts = onlyNewPosts
	}

	if expr != nil {
		matched := make([]KnitterPost, 0, len(posts))
		for _, p := range posts {
			haystack := strings.ToLower(p.Author + " " + p.Text)
			if expr.Eval(haystack) {
				matched = append(matched, p)
			}
		}
		posts = matched
	}

	if len(posts) > opts.Limit {
		posts = posts[:opts.Limit]
	}

	if opts.ImagesDir != "" {
		for i := range posts {
			if len(posts[i].Images) == 0 {
				continue
			}
			localPaths, dlWarns := downloadImages(ctx, client, posts[i].Images, opts.ImagesDir)
			posts[i].LocalImages = localPaths
			warnings = append(warnings, dlWarns...)
		}
	}

	if opts.Format == "json" {
		_ = output.WriteJSON(opts.Out, map[string]any{ // best-effort: stdout/temp I/O
			"ok":       true,
			"tool":     "knitter",
			"count":    len(posts),
			"posts":    posts,
			"warnings": warnings,
		})
	} else {
		if len(posts) == 0 {
			fmt.Fprintln(opts.Out, "No posts matched.")
		}
		for _, p := range posts {
			newBadge := ""
			if p.IsNew {
				newBadge = " [NEW]"
			}
			fmt.Fprintf(opts.Out, "%s (%s)%s\n%s\n%s\n", p.Author, p.Published, newBadge, p.Text, p.URL)
			if len(p.LocalImages) > 0 {
				fmt.Fprintf(opts.Out, "  images: %s\n", strings.Join(p.LocalImages, ", "))
			}
			fmt.Fprintln(opts.Out)
		}
		for _, w := range warnings {
			fmt.Fprintf(opts.ErrOut, "warning: %s\n", w)
		}
	}

	return 0
}

func defaultKnitterArchivePath() string {
	if env := strings.TrimSpace(os.Getenv("KNITTER_ARCHIVE")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "knitter", "archive.jsonl")
	}
	return filepath.Join(home, ".cache", "knitter", "archive.jsonl")
}

func resolveKnitterInstances(ctx context.Context, client *http.Client, explicit []string, statusAPIURL string) []string {
	seen := make(map[string]struct{})
	add := func(raw string, out *[]string) {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		*out = append(*out, u)
	}

	var out []string
	for _, u := range explicit {
		add(u, &out)
	}
	if len(out) > 0 {
		return out
	}

	if env := os.Getenv("KNITTER_INSTANCES"); env != "" {
		for _, u := range strings.Split(env, ",") {
			add(u, &out)
		}
		if len(out) > 0 {
			return out
		}
	}

	// Discover healthy instances from status.d420.de.
	discovered := discoverStatusInstances(ctx, client, statusAPIURL)
	for _, u := range discovered {
		add(u, &out)
	}
	return out
}

func discoverStatusInstances(ctx context.Context, client *http.Client, statusURL string) []string {
	reqCtx, cancel := context.WithTimeout(ctx, knitterHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, statusURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", knitterUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil
	}

	var payload struct {
		Hosts []struct {
			URL       string `json:"url"`
			Healthy   bool   `json:"healthy"`
			RSS       bool   `json:"rss"`
			IsBadHost bool   `json:"is_bad_host"`
			Points    int    `json:"points"`
			PingAvg   int    `json:"ping_avg"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}

	type cand struct {
		url    string
		points int
		ping   int
	}
	var cands []cand
	for _, h := range payload.Hosts {
		if h.Healthy && h.RSS && !h.IsBadHost && strings.HasPrefix(h.URL, "https://") {
			ping := h.PingAvg
			if ping <= 0 {
				ping = 99999
			}
			cands = append(cands, cand{
				url:    strings.TrimRight(h.URL, "/"),
				points: h.Points,
				ping:   ping,
			})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].points != cands[j].points {
			return cands[i].points > cands[j].points
		}
		return cands[i].ping < cands[j].ping
	})
	urls := make([]string, 0, len(cands))
	for _, c := range cands {
		urls = append(urls, c.url)
	}
	return urls
}

func probeKnitterInstances(ctx context.Context, client *http.Client, instances []string) []KnitterProbeResult {
	results := make([]KnitterProbeResult, 0, len(instances))
	for _, inst := range instances {
		start := time.Now()
		probeURL := inst + "/rss"
		reqCtx, cancel := context.WithTimeout(ctx, knitterHTTPTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeURL, nil)
		if err != nil {
			cancel()
			results = append(results, KnitterProbeResult{
				Instance:  inst,
				OK:        false,
				LatencyMs: time.Since(start).Milliseconds(),
				Error:     err.Error(),
			})
			continue
		}
		req.Header.Set("User-Agent", knitterUserAgent)
		resp, err := client.Do(req)
		elapsed := time.Since(start).Milliseconds()
		if err != nil {
			cancel()
			results = append(results, KnitterProbeResult{
				Instance:  inst,
				OK:        false,
				LatencyMs: elapsed,
				Error:     err.Error(),
			})
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		cancel()

		ok := resp.StatusCode >= 200 && resp.StatusCode < 400
		errMsg := ""
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			errMsg = fmt.Sprintf("blocked/rate-limited (HTTP %d)", resp.StatusCode)
		} else if !ok {
			errMsg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		results = append(results, KnitterProbeResult{
			Instance:  inst,
			OK:        ok,
			Status:    resp.StatusCode,
			LatencyMs: elapsed,
			Error:     errMsg,
		})
	}
	return results
}

func fetchKnitterUsers(ctx context.Context, client *http.Client, users, instances []string, limit int) ([]KnitterPost, []string) {
	var allPosts []KnitterPost
	var warnings []string
	seenURL := make(map[string]struct{})

	for _, rawUser := range users {
		handle := strings.TrimPrefix(strings.TrimSpace(rawUser), "@")
		if handle == "" {
			continue
		}
		fetched := false
		var lastErr string
		for _, inst := range instances {
			feedURL := fmt.Sprintf("%s/%s/rss", strings.TrimRight(inst, "/"), url.PathEscape(handle))
			posts, status, err := fetchNitterRSS(ctx, client, feedURL, inst, limit)
			if err != nil {
				if status == http.StatusForbidden || status == http.StatusTooManyRequests {
					lastErr = fmt.Sprintf("%s blocked/rate-limited (HTTP %d)", inst, status)
				} else {
					lastErr = fmt.Sprintf("%s: %v", inst, err)
				}
				continue
			}
			for _, p := range posts {
				if _, dup := seenURL[p.URL]; dup {
					continue
				}
				seenURL[p.URL] = struct{}{}
				allPosts = append(allPosts, p)
			}
			fetched = true
			break
		}
		if !fetched {
			warnings = append(warnings, fmt.Sprintf("@%s failed across %d instance(s): %s", handle, len(instances), lastErr))
		}
	}
	return allPosts, warnings
}

type rssDocument struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string         `xml:"title"`
	Link        string         `xml:"link"`
	Description string         `xml:"description"`
	PubDate     string         `xml:"pubDate"`
	Author      string         `xml:"author"`
	Creator     string         `xml:"creator"`
	Enclosures  []rssEnclosure `xml:"enclosure"`
	Media       []rssMedia     `xml:"content"`
	Thumbs      []rssMedia     `xml:"thumbnail"`
}

type rssEnclosure struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

type rssMedia struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

func fetchNitterRSS(ctx context.Context, client *http.Client, feedURL, instance string, limit int) ([]KnitterPost, int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, knitterHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", knitterUserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if looksLikeChallenge(body) {
		return nil, http.StatusForbidden, errors.New("challenge/captcha page detected")
	}

	posts, err := parseNitterRSS(body, instance, limit)
	return posts, resp.StatusCode, err
}

func parseNitterRSS(xmlBytes []byte, instance string, limit int) ([]KnitterPost, error) {
	var doc rssDocument
	if err := xml.Unmarshal(xmlBytes, &doc); err != nil {
		return nil, err
	}
	instParsed, _ := url.Parse(instance)
	instHost := ""
	if instParsed != nil {
		instHost = strings.ToLower(instParsed.Host)
	}

	items := doc.Channel.Items
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}

	posts := make([]KnitterPost, 0, len(items))
	for _, it := range items {
		author := strings.TrimSpace(it.Creator)
		if author == "" {
			author = strings.TrimSpace(it.Author)
		}
		title := strings.TrimSpace(html.UnescapeString(it.Title))
		unescDesc := html.UnescapeString(it.Description)
		cleanDesc := strings.TrimSpace(multiSpaceRe.ReplaceAllString(htmlTagRe.ReplaceAllString(unescDesc, " "), " "))

		body := title
		if len(cleanDesc) >= len(title) {
			body = cleanDesc
		}

		rawImgs := make([]string, 0)
		for _, m := range htmlImgSrcRe.FindAllStringSubmatch(unescDesc, -1) {
			if len(m) > 1 {
				rawImgs = append(rawImgs, m[1])
			}
		}
		for _, enc := range it.Enclosures {
			u := strings.TrimSpace(enc.URL)
			t := strings.ToLower(strings.TrimSpace(enc.Type))
			if u != "" && (t == "" || strings.HasPrefix(t, "image/")) {
				rawImgs = append(rawImgs, u)
			}
		}
		for _, med := range append(it.Media, it.Thumbs...) {
			u := strings.TrimSpace(med.URL)
			t := strings.ToLower(strings.TrimSpace(med.Type))
			if u != "" && (t == "" || strings.HasPrefix(t, "image/")) {
				rawImgs = append(rawImgs, u)
			}
		}

		imgSeen := make(map[string]struct{}, len(rawImgs))
		images := make([]string, 0, len(rawImgs))
		for _, raw := range rawImgs {
			u := resolveRelativeURL(instance, html.UnescapeString(strings.TrimSpace(raw)))
			if u == "" {
				continue
			}
			if _, ok := imgSeen[u]; ok {
				continue
			}
			imgSeen[u] = struct{}{}
			images = append(images, u)
		}

		link := strings.TrimSpace(it.Link)
		if parsedLink, err := url.Parse(link); err == nil && instHost != "" && strings.ToLower(parsedLink.Host) == instHost {
			link = "https://x.com" + parsedLink.Path
		}

		posts = append(posts, KnitterPost{
			Author:    author,
			Published: strings.TrimSpace(it.PubDate),
			Text:      body,
			URL:       link,
			Source:    instance,
			Images:    images,
		})
	}
	return posts, nil
}

func resolveRelativeURL(base, ref string) string {
	if ref == "" {
		return ""
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if r.IsAbs() {
		return r.String()
	}
	b, err := url.Parse(strings.TrimRight(base, "/") + "/")
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

func downloadImages(ctx context.Context, client *http.Client, imgURLs []string, dir string) ([]string, []string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, []string{fmt.Sprintf("mkdir %s: %v", dir, err)}
	}
	var localPaths []string
	var warnings []string

	for _, rawURL := range imgURLs {
		sum := sha256.Sum256([]byte(rawURL))
		prefix := hex.EncodeToString(sum[:8])
		ext := inferImageExt(rawURL)
		dest := filepath.Join(dir, prefix+ext)

		if st, err := os.Stat(dest); err == nil && st.Size() > 0 {
			localPaths = append(localPaths, dest)
			continue
		}

		reqCtx, cancel := context.WithTimeout(ctx, knitterHTTPTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			cancel()
			warnings = append(warnings, fmt.Sprintf("image request %s: %v", rawURL, err))
			continue
		}
		req.Header.Set("User-Agent", knitterUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			warnings = append(warnings, fmt.Sprintf("image download %s: %v", rawURL, err))
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			warnings = append(warnings, fmt.Sprintf("image %s: HTTP %d", rawURL, resp.StatusCode))
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, knitterMaxImgBytes))
		resp.Body.Close()
		cancel()
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("image read %s: %v", rawURL, err))
			continue
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			warnings = append(warnings, fmt.Sprintf("image write %s: %v", dest, err))
			continue
		}
		localPaths = append(localPaths, dest)
	}
	return localPaths, warnings
}

func inferImageExt(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err == nil {
		ext := strings.ToLower(filepath.Ext(u.Path))
		switch ext {
		case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif":
			return ext
		}
	}
	return ".jpg"
}

func looksLikeChallenge(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	sample := body
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	low := strings.ToLower(string(sample))
	if strings.Contains(low, "<rss") || strings.Contains(low, "<feed") {
		return false
	}
	return strings.Contains(low, "cf-browser-verification") ||
		strings.Contains(low, "just a moment...") ||
		strings.Contains(low, "g-recaptcha") ||
		strings.Contains(low, "hcaptcha") ||
		strings.Contains(low, "verify you are human")
}

// --- Pure-Go JSONL local archive ---

type jsonlArchive struct {
	path string
}

func newJSONLArchive(path string) *jsonlArchive {
	return &jsonlArchive{path: path}
}

func (a *jsonlArchive) LoadAll() ([]KnitterPost, error) {
	f, err := os.Open(a.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var posts []KnitterPost
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var p KnitterPost
		if err := json.Unmarshal([]byte(line), &p); err != nil {
			continue
		}
		p.IsNew = false
		posts = append(posts, p)
	}
	if err := scanner.Err(); err != nil {
		return posts, err
	}
	// Return newest first (reverse order of append, or sorted by FirstSeen desc).
	sort.SliceStable(posts, func(i, j int) bool {
		return posts[i].FirstSeen > posts[j].FirstSeen
	})
	return posts, nil
}

func (a *jsonlArchive) SavePosts(posts []KnitterPost) ([]KnitterPost, error) {
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return posts, err
	}

	existing := make(map[string]struct{})
	if loaded, err := a.LoadAll(); err == nil {
		for _, p := range loaded {
			existing[p.URL] = struct{}{}
		}
	}

	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return posts, err
	}
	defer f.Close()

	now := time.Now().Unix()
	out := make([]KnitterPost, len(posts))
	for i, p := range posts {
		if _, seen := existing[p.URL]; !seen && p.URL != "" {
			p.IsNew = true
			p.FirstSeen = now
			existing[p.URL] = struct{}{}
			rec := p
			rec.IsNew = false
			if line, err := json.Marshal(rec); err == nil {
				_, _ = f.Write(append(line, '\n'))
			}
		} else {
			p.IsNew = false
		}
		out[i] = p
	}
	return out, nil
}

// --- Boolean query parser & evaluator ---

type boolExpr interface {
	Eval(haystack string) bool
}

type termExpr struct {
	term string
}

func (t termExpr) Eval(haystack string) bool {
	return strings.Contains(haystack, t.term)
}

type notExpr struct {
	inner boolExpr
}

func (n notExpr) Eval(haystack string) bool {
	return !n.inner.Eval(haystack)
}

type andExpr struct {
	left, right boolExpr
}

func (a andExpr) Eval(haystack string) bool {
	return a.left.Eval(haystack) && a.right.Eval(haystack)
}

type orExpr struct {
	left, right boolExpr
}

func (o orExpr) Eval(haystack string) bool {
	return o.left.Eval(haystack) || o.right.Eval(haystack)
}

type boolParser struct {
	tokens []string
	pos    int
}

func parseBoolQuery(query string) (boolExpr, error) {
	rawTokens := boolTokenRe.FindAllString(strings.TrimSpace(query), -1)
	if len(rawTokens) == 0 {
		return nil, nil
	}
	p := &boolParser{tokens: rawTokens}
	expr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.tokens) {
		return nil, fmt.Errorf("unexpected token %q", p.tokens[p.pos])
	}
	return expr, nil
}

func (p *boolParser) peek() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.pos]
}

func (p *boolParser) next() string {
	tok := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *boolParser) parseOr() (boolExpr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for strings.EqualFold(p.peek(), "OR") {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = orExpr{left: left, right: right}
	}
	return left, nil
}

func (p *boolParser) parseAnd() (boolExpr, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.tokens) {
		pk := p.peek()
		if pk == ")" || strings.EqualFold(pk, "OR") {
			break
		}
		if strings.EqualFold(pk, "AND") {
			p.next()
		}
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = andExpr{left: left, right: right}
	}
	return left, nil
}

func (p *boolParser) parseNot() (boolExpr, error) {
	if strings.EqualFold(p.peek(), "NOT") {
		p.next()
		inner, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return notExpr{inner: inner}, nil
	}
	return p.parsePrimary()
}

func (p *boolParser) parsePrimary() (boolExpr, error) {
	tok := p.peek()
	if tok == "" {
		return nil, errors.New("unexpected end of query")
	}
	if tok == "(" {
		p.next()
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.peek() != ")" {
			return nil, errors.New("unmatched '('")
		}
		p.next()
		return inner, nil
	}
	if tok == ")" {
		return nil, errors.New("unexpected ')'")
	}
	p.next()
	neg := false
	if strings.HasPrefix(tok, "-") && len(tok) > 1 {
		neg = true
		tok = tok[1:]
	}
	if len(tok) >= 2 && strings.HasPrefix(tok, `"`) && strings.HasSuffix(tok, `"`) {
		tok = tok[1 : len(tok)-1]
	}
	expr := boolExpr(termExpr{term: strings.ToLower(tok)})
	if neg {
		return notExpr{inner: expr}, nil
	}
	return expr, nil
}
