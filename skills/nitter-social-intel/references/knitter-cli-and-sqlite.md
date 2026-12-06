# Honkware/knitter CLI (`4dfc776`) and SQLite Reference

Exact interface, endpoint failover mechanics, image pulling, and SQLite archive queries verified against `Honkware/knitter` commit `4dfc776`.

## Bootstrap and Upgrade

Requires Python 3.11+ with zero external dependencies. Check whether an installed `knitter` already supports `--images` and `--probe`, or bootstrap into `~/.cache/knitter-cli`:

```bash
if ! command -v knitter >/dev/null 2>&1 || ! knitter --help | grep -q -- '--images'; then
  if [ -d ~/.cache/knitter-cli/.git ]; then
    git -C ~/.cache/knitter-cli pull --ff-only
  else
    git clone https://github.com/Honkware/knitter ~/.cache/knitter-cli
  fi
fi
```

Run via `knitter ...` if installed with `pip install -e ~/.cache/knitter-cli`, or directly via `python3 ~/.cache/knitter-cli/knitter.py ...`.

## CLI Flags and Behavior

| Flag | Default | Exact Behavior in `4dfc776` |
|---|---|---|
| `query` | `""` | Positional term or boolean AST (`AND`, `OR`, `NOT`, `-term`, `"phrase"`, `(...)`; whitespace means `AND`). |
| `-u`, `--user` | `[]` | Repeatable account handle (`@` stripped). When given with `query`, `knitter` skips `/search/rss` (`seeds = []`) and filters the fetched user RSS feeds client-side. |
| `-i`, `--instance` | `[]` | Repeatable custom base URL overriding `status.d420.de` and `KNITTER_INSTANCES`. |
| `-n`, `--limit` | `15` | Max posts parsed per feed (or max returned in `--local`). |
| `--new` | `False` | Filter live output to posts newly inserted into SQLite (`post.is_new == True`). |
| `--local` | `False` | Read `max(limit, 500)` rows from `posts` ordered by `first_seen DESC`, apply `query`, slice to `limit`. Still pulls `--images` if passed; ignores `--new`. |
| `--images DIR` | `None` | Download post image attachments into `DIR` and emit `local_images` paths in `--json` mode. |
| `--probe` | `False` | Check `/{handle}/rss` (default `x`) and `/search/rss?f=tweets&q={query}` (default `test`) across instances; print status table or JSON. |
| `--json` | `False` | Emit JSON array of posts (`author`, `published`, `text`, `url`, `source`, `is_new`, `images`, plus `local_images` when downloaded) or `--probe` array. |

### Environment Variables and Pacing Constants

- `KNITTER_DB`: SQLite file path (default `~/.cache/knitter/knitter.db`).
- `KNITTER_INSTANCES`: comma-separated instance URLs bypassing `status.d420.de`.
- `KNITTER_DELAY`: minimum seconds between live requests (`1.5` default), raised to `robots.txt` `Crawl-delay` when larger.
- `INSTANCES_TTL = 3600`: discovery list cache duration; on `status.d420.de` errors (including HTTP 429), `discover_instances` falls back to the stale cached list in `kv`.
- `FEED_TTL = 900`: conditional `ETag` / `Last-Modified` feed XML cache (`304 Not Modified` refreshes timestamp).
- `MAX_SEEDS = 6`: maximum `/search/rss` seed branches expanded from `plan_seeds(ast)`.

## `--probe` Workflow and Endpoint-Scoped Cooldowns

Nitter mirrors frequently disable search (`HTTP 404` or `403`) while keeping user timelines or `/pic/...` media functional. Before running large multi-query sweeps, inspect instance health:

```bash
python3 ~/.cache/knitter-cli/knitter.py --probe --json
```

When `--probe` reports `search: "HTTP 404"` on one host and `search: "ok"` on another, `knitter` handles this automatically during normal fetches via scoped cooldown keys stored in `kv`:

| Cooldown Key | Trigger | Scope Blocked |
|---|---|---|
| `cd:{base}` | `robots.txt` HTTP `401`, `403`, or `429` | All requests to `{base}` |
| `cd:search:{base}` | `/search/rss` HTTP `404`, non-RSS HTML, or `401`/`403`/`429` | Search only; `user` and `media` stay enabled on `{base}` |
| `cd:user:{base}` | `/{handle}/rss` non-RSS HTML or `401`/`403`/`429` (user `404` caches empty feed `900s` without cooldown) | User feeds only |
| `cd:media:{base}` | `/pic/...` non-image/HTML payload or `401`/`403`/`429` | Image downloads only |

Cooldown length is `max(60.0, Retry-After)` when the server returns an integer `Retry-After` header, otherwise `3600` seconds.

## Image Pulling (`--images <dir>`)

`_parse_rss` collects images from HTML `<img>` tags inside `<description>`, `<enclosure type="image/...">`, `<media:content>`, and `<media:thumbnail>`, resolving relative paths against the serving instance.

When `--images <dir>` is passed:
1. Each image URL hashes to `<dir>/<sha256(url)[:16]><ext>` (`.jpg`, `.jpeg`, `.png`, `.webp`, `.gif`, `.avif` inferred from `Content-Type` or URL path).
2. Existing non-empty `<digest>.*` files skip network fetches.
3. For Nitter `/pic/...` proxy URLs, `fetch_image` tries the source origin first and fails over across discovered instances if the origin returns HTML/bot-gate pages or `401`/`403`/`429`.
4. Read downloaded PNG/JPG/WebP artifacts directly with `view_file` for visual inspection.

## SQLite WAL Schema and Queries

`Store` initializes `~/.cache/knitter/knitter.db` with `PRAGMA journal_mode=WAL` and three tables:

```sql
CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT NOT NULL, ts REAL NOT NULL);
CREATE TABLE feeds (k TEXT PRIMARY KEY, inst TEXT NOT NULL, etag TEXT, lm TEXT, xml TEXT NOT NULL, ts REAL NOT NULL);
CREATE TABLE posts (
    url TEXT PRIMARY KEY,
    author TEXT NOT NULL,
    published TEXT NOT NULL,
    text TEXT NOT NULL,
    source TEXT NOT NULL,
    first_seen REAL NOT NULL,
    images TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX idx_posts_seen ON posts(first_seen DESC);
```

Instance links matching the serving Nitter host are normalized into `https://x.com/<user>/status/<id>` (stripping `#m`), deduplicating posts across instances.

Useful inspection queries:

```bash
# Check active endpoint cooldowns and expiry timestamps
sqlite3 ~/.cache/knitter/knitter.db "
SELECT k, datetime(CAST(v AS REAL), 'unixepoch', 'localtime') AS until
FROM kv WHERE k LIKE 'cd:%' AND CAST(v AS REAL) > unixepoch('now');
"

# List archived posts that include image attachments from the past 7 days
sqlite3 ~/.cache/knitter/knitter.db "
SELECT author, published, url, images
FROM posts
WHERE json_array_length(images) > 0
  AND first_seen > unixepoch('now', '-7 days')
ORDER BY first_seen DESC LIMIT 20;
"

# Count posts archived per day
sqlite3 ~/.cache/knitter/knitter.db "
SELECT date(first_seen, 'unixepoch', 'localtime') AS day, count(*)
FROM posts GROUP BY day ORDER BY day DESC LIMIT 14;
"
```
