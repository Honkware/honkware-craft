#!/usr/bin/env python3
"""Multi-source real-time social and technical triangulation aggregator."""
from __future__ import annotations

import argparse
import concurrent.futures
import email.utils
import html
import json
import math
import os
import pathlib
import re
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from collections import Counter, defaultdict
from dataclasses import asdict, dataclass, field
from datetime import datetime, timezone

HTTP_TIMEOUT = 10.0
USER_AGENT = "social-pulse/0.2 (+https://github.com/Honkware/knitter)"

ALL_SOURCES = ("knitter", "hn", "github", "hf", "reddit", "lobsters", "arxiv")
BADGE_MAP = {
    "hn": "HN",
    "github": "GH",
    "hf": "HF",
    "arxiv": "arXiv",
    "lobsters": "Lobsters",
    "reddit": "Reddit",
    "knitter": "X",
}
BADGE_ORDER = ("HN", "GH", "HF", "arXiv", "Lobsters", "Reddit", "X")

TRACKING_PARAMS = {
    "ref",
    "ref_src",
    "source",
    "fbclid",
    "gclid",
    "mc_cid",
    "mc_eid",
    "si",
    "s",
    "t",
    "feature",
    "igshid",
}
GH_RESERVED_ROOTS = {
    "about",
    "collections",
    "enterprise",
    "events",
    "explore",
    "features",
    "login",
    "marketplace",
    "orgs",
    "pricing",
    "search",
    "security",
    "settings",
    "signup",
    "solutions",
    "sponsors",
    "topics",
    "trending",
}
LOBSTERS_TAG_HINTS = {
    "rust": ("rust",),
    "design": ("design", "web"),
    "ui": ("design", "web"),
    "css": ("css", "web"),
    "webui": ("web", "design"),
    "frontend": ("web", "javascript"),
    "llm": ("ai",),
    "ai": ("ai",),
    "inference": ("ai", "performance"),
    "compiler": ("compilers",),
    "compilers": ("compilers",),
    "security": ("security",),
    "cve": ("security",),
    "kernel": ("linux", "c"),
    "linux": ("linux",),
    "python": ("python",),
    "go": ("go",),
    "zig": ("zig", "c"),
    "postgres": ("databases",),
    "sqlite": ("databases",),
    "database": ("databases",),
    "quant": ("finance",),
    "crypto": ("cryptography",),
}

_URL_IN_TEXT_RE = re.compile(r"https?://[^\s<>()\"'\]]+", re.IGNORECASE)
_ARXIV_PATH_RE = re.compile(
    r"^/(?:abs|pdf|html|e-print)/([0-9]{4}\.[0-9]{4,5}|[a-z-]+/[0-9]{7})(?:v\d+)?(?:\.pdf)?$",
    re.IGNORECASE,
)
_HF_PAPER_PATH_RE = re.compile(r"^/papers/([0-9]{4}\.[0-9]{4,5})(?:v\d+)?/?$", re.IGNORECASE)
_X_STATUS_RE = re.compile(r"^/([A-Za-z0-9_]+)/status/([0-9]+)")
_TOKEN_RE = re.compile(r"[a-z0-9][a-z0-9._-]*")
_BOOL_TOKEN_RE = re.compile(r'"[^"]+"|[^\s()]+')
_TITLE_PREFIX_RE = re.compile(r"^(?:show hn|ask hn|launch hn|tell hn)\s*:\s*", re.IGNORECASE)
_WS_RE = re.compile(r"\s+")


@dataclass(slots=True)
class EvidenceItem:
    source: str
    title: str
    url: str
    discussion_url: str
    author: str
    published_ts: float | None
    engagement: float
    snippet: str
    tags: tuple[str, ...] = ()
    local_images: tuple[str, ...] = ()
    pin_age_floor: bool = False


@dataclass(slots=True)
class SourceBatch:
    source: str
    label: str
    status: str
    items: list[EvidenceItem] = field(default_factory=list)
    elapsed_ms: int = 0
    error: str | None = None


@dataclass(slots=True)
class Cluster:
    canonical_key: str
    canonical_url: str
    title: str
    snippet: str
    badges: tuple[str, ...]
    sources: tuple[str, ...]
    items: list[EvidenceItem]
    age_days: float
    engagement: float
    bm25: float
    corroboration: float
    score: float
    local_images: tuple[str, ...]
    evidence_urls: tuple[str, ...]


def canonicalize_url(raw_url: str) -> tuple[str, str]:
    """Return (canonical_url, cluster_key) normalizing tracking params, arXiv, GitHub, and X URLs."""
    cleaned = raw_url.strip().rstrip(".,);]")
    if not cleaned:
        return "", ""
    parts = urllib.parse.urlsplit(cleaned)
    if parts.scheme not in ("http", "https") or not parts.netloc:
        return cleaned, cleaned

    host = parts.netloc.lower()
    if host.startswith("www."):
        host = host[4:]
    path = re.sub(r"/+", "/", parts.path or "/")

    if host in ("arxiv.org", "export.arxiv.org", "ar5iv.labs.arxiv.org"):
        if m := _ARXIV_PATH_RE.match(path):
            aid = m.group(1).lower()
            canon = f"https://arxiv.org/abs/{aid}"
            return canon, f"arxiv:{aid}"
    if host == "huggingface.co":
        if m := _HF_PAPER_PATH_RE.match(path):
            aid = m.group(1).lower()
            canon = f"https://arxiv.org/abs/{aid}"
            return canon, f"arxiv:{aid}"

    if host == "github.com":
        segs = [s for s in path.split("/") if s]
        if len(segs) >= 2 and segs[0].lower() not in GH_RESERVED_ROOTS:
            owner = segs[0].lower()
            repo = segs[1].removesuffix(".git").lower()
            canon = f"https://github.com/{owner}/{repo}"
            return canon, f"gh:{owner}/{repo}"

    if host in ("twitter.com", "mobile.twitter.com", "m.twitter.com", "x.com", "mobile.x.com"):
        if m := _X_STATUS_RE.match(path):
            user = m.group(1).lower()
            sid = m.group(2)
            canon = f"https://x.com/{user}/status/{sid}"
            return canon, f"x:{user}/status/{sid}"
        host = "x.com"

    kept_q = [
        (k, v)
        for k, v in urllib.parse.parse_qsl(parts.query, keep_blank_values=False)
        if not k.lower().startswith("utm_") and k.lower() not in TRACKING_PARAMS
    ]
    kept_q.sort()
    query_str = urllib.parse.urlencode(kept_q, doseq=True)
    norm_path = path.rstrip("/") or "/"
    if norm_path == "/" and not query_str:
        canon = f"https://{host}"
    else:
        canon = urllib.parse.urlunsplit(("https", host, norm_path if norm_path != "/" else "", query_str, ""))
    return canon, canon


def parse_query_terms(query: str) -> tuple[list[str], list[str], str, list[str]]:
    """Extract (positive_tokens, negative_tokens, api_query, phrases) from query."""
    pos_tokens: list[str] = []
    neg_tokens: list[str] = []
    phrases: list[str] = []
    api_parts: list[str] = []

    for tok in _BOOL_TOKEN_RE.findall(query.strip()):
        upper = tok.upper()
        if upper in ("AND", "OR", "NOT"):
            continue
        if tok.startswith("-") and len(tok) > 1:
            term = tok[1:].strip('"').lower()
            neg_tokens.extend(_TOKEN_RE.findall(term))
            continue
        quoted = len(tok) >= 2 and tok[0] == '"' and tok[-1] == '"'
        raw = tok[1:-1] if quoted else tok
        if quoted and " " in raw:
            phrases.append(raw.lower())
        api_parts.append(raw)
        for sub in _TOKEN_RE.findall(raw.lower()):
            pos_tokens.append(sub)
            if "-" in sub or "." in sub or "_" in sub:
                for piece in re.split(r"[-._]+", sub):
                    if len(piece) >= 2 and piece not in pos_tokens:
                        pos_tokens.append(piece)

    pos_unique = list(dict.fromkeys(pos_tokens))
    neg_unique = list(dict.fromkeys(neg_tokens))
    api_query = " ".join(api_parts).strip()
    if len(pos_unique) >= 2 and not phrases:
        phrases.append(" ".join(api_parts).lower())
    return pos_unique, neg_unique, api_query, phrases


def parse_timestamp(raw: str | int | float | None) -> float | None:
    if raw is None or raw == "":
        return None
    if isinstance(raw, (int, float)):
        return float(raw)
    text = str(raw).strip()
    if not text:
        return None
    try:
        iso = text[:-1] + "+00:00" if text.endswith("Z") else text
        dt = datetime.fromisoformat(iso)
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        return dt.timestamp()
    except ValueError:
        pass
    try:
        dt = email.utils.parsedate_to_datetime(text)
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        return dt.timestamp()
    except (TypeError, ValueError):
        return None


def http_get(url: str, timeout: float = HTTP_TIMEOUT, accept: str = "application/json") -> bytes:
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT, "Accept": accept})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return resp.read()


def find_knitter_cmd() -> list[str] | None:
    env_bin = os.environ.get("KNITTER_BIN", "").strip()
    if env_bin:
        p = pathlib.Path(env_bin).expanduser()
        if p.is_file():
            return [sys.executable, str(p)] if p.suffix == ".py" else [str(p)]
    if exe := shutil.which("knitter"):
        return [exe]
    for candidate in (
        pathlib.Path.home() / ".cache" / "knitter-cli" / "knitter.py",
        pathlib.Path.home() / "knitter" / "knitter.py",
    ):
        if candidate.is_file():
            return [sys.executable, str(candidate)]
    return None


def fetch_knitter(
    query: str,
    handles: list[str],
    limit: int,
    days: int,
    pull_images: pathlib.Path | None,
    now_ts: float,
) -> SourceBatch:
    t0 = time.monotonic()
    cmd_base = find_knitter_cmd()
    if cmd_base is None:
        return SourceBatch("knitter", "X", "skipped", [], int((time.monotonic() - t0) * 1000), "knitter CLI not found")

    calls: list[list[str]] = []
    img_flags = ["--images", str(pull_images)] if pull_images else []
    q_clean = query.strip()
    if q_clean:
        has_bool = any(op in q_clean for op in (" AND ", " OR ", " NOT ", '"', "(", ")"))
        plain_words = [w for w in q_clean.split() if not w.startswith("-")]
        if not has_bool and len(plain_words) >= 3:
            knitter_q = f'"{plain_words[-2]} {plain_words[-1]}" OR {plain_words[0]}'
        else:
            knitter_q = q_clean
        calls.append([*cmd_base, "--json", "-n", str(limit), *img_flags, knitter_q])
    if handles:
        user_flags = [arg for h in handles for arg in ("-u", h.lstrip("@"))]
        calls.append([*cmd_base, "--json", "-n", str(limit), *img_flags, *user_flags])

    raw_posts: dict[str, dict] = {}
    live_errors: list[str] = []
    used_local = False

    for args in calls:
        try:
            proc = subprocess.run(args, capture_output=True, text=True, timeout=45, check=False)
            if proc.returncode == 0 and proc.stdout.strip():
                for row in json.loads(proc.stdout):
                    if isinstance(row, dict) and row.get("url"):
                        raw_posts.setdefault(row["url"], row)
                continue
            err_msg = (proc.stderr or proc.stdout or f"exit {proc.returncode}").strip().splitlines()[-1]
            live_errors.append(err_msg)
        except (subprocess.SubprocessError, json.JSONDecodeError, OSError) as exc:
            live_errors.append(str(exc))

    if not raw_posts and live_errors and query.strip():
        local_args = [*cmd_base, "--local", "--json", "-n", str(limit), *img_flags, query.strip()]
        try:
            proc = subprocess.run(local_args, capture_output=True, text=True, timeout=15, check=False)
            if proc.returncode == 0 and proc.stdout.strip():
                for row in json.loads(proc.stdout):
                    if isinstance(row, dict) and row.get("url"):
                        raw_posts.setdefault(row["url"], row)
                if raw_posts:
                    used_local = True
        except (subprocess.SubprocessError, json.JSONDecodeError, OSError) as exc:
            live_errors.append(f"local: {exc}")

    cutoff = now_ts - days * 86400.0
    items: list[EvidenceItem] = []
    for row in raw_posts.values():
        ts = parse_timestamp(row.get("published"))
        if ts is not None and ts < cutoff:
            continue
        post_url = str(row.get("url") or "").strip()
        text = _WS_RE.sub(" ", str(row.get("text") or "")).strip()
        author = str(row.get("author") or "").strip()
        target_url = post_url
        for match in _URL_IN_TEXT_RE.findall(text):
            canon, _ = canonicalize_url(match)
            host = urllib.parse.urlsplit(canon).netloc.lower()
            if host and host not in ("x.com", "twitter.com", "t.co", "pic.x.com", "pbs.twimg.com"):
                target_url = canon
                break
        local_imgs = tuple(str(p) for p in (row.get("local_images") or []) if p)
        imgs_count = len(row.get("images") or [])
        title = f"{author}: {text[:100]}" if author else text[:110]
        items.append(
            EvidenceItem(
                source="knitter",
                title=title,
                url=target_url,
                discussion_url=post_url,
                author=author,
                published_ts=ts,
                engagement=1.0 + 0.5 * imgs_count,
                snippet=text[:240],
                local_images=local_imgs,
            )
        )

    elapsed = int((time.monotonic() - t0) * 1000)
    if items:
        status = "local-cache" if used_local else "ok"
        return SourceBatch("knitter", "X", status, items, elapsed, "; ".join(live_errors) if used_local else None)
    if live_errors:
        return SourceBatch("knitter", "X", "skipped", [], elapsed, "; ".join(live_errors))
    return SourceBatch("knitter", "X", "ok", [], elapsed)


def fetch_hn(api_query: str, limit: int, days: int, now_ts: float) -> SourceBatch:
    t0 = time.monotonic()
    cutoff = int(now_ts - days * 86400)
    per_page = min(max(limit * 2, 20), 50)
    params = urllib.parse.urlencode(
        {
            "query": api_query,
            "optionalWords": api_query,
            "tags": "story",
            "numericFilters": f"created_at_i>{cutoff}",
            "hitsPerPage": str(per_page),
        }
    )
    url = f"https://hn.algolia.com/api/v1/search?{params}"
    try:
        payload = json.loads(http_get(url))
    except urllib.error.HTTPError as exc:
        return SourceBatch("hn", "HN", "skipped", [], int((time.monotonic() - t0) * 1000), f"HTTP {exc.code}")
    except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
        return SourceBatch("hn", "HN", "skipped", [], int((time.monotonic() - t0) * 1000), str(exc))

    items: list[EvidenceItem] = []
    for hit in payload.get("hits") or []:
        oid = str(hit.get("objectID") or "").strip()
        title = _WS_RE.sub(" ", str(hit.get("title") or "")).strip()
        if not oid or not title:
            continue
        disc_url = f"https://news.ycombinator.com/item?id={oid}"
        target_url = str(hit.get("url") or "").strip() or disc_url
        pts = float(hit.get("points") or 0)
        cmts = float(hit.get("num_comments") or 0)
        raw_txt = html.unescape(re.sub(r"<[^>]+>", " ", str(hit.get("story_text") or "")))
        snippet = _WS_RE.sub(" ", raw_txt).strip()[:240]
        items.append(
            EvidenceItem(
                source="hn",
                title=title,
                url=target_url,
                discussion_url=disc_url,
                author=str(hit.get("author") or ""),
                published_ts=parse_timestamp(hit.get("created_at_i") or hit.get("created_at")),
                engagement=max(1.0, pts + 2.0 * cmts),
                snippet=snippet,
            )
        )
    return SourceBatch("hn", "HN", "ok", items, int((time.monotonic() - t0) * 1000))


def fetch_github(api_query: str, limit: int, days: int, now_ts: float) -> SourceBatch:
    t0 = time.monotonic()
    cutoff_date = datetime.fromtimestamp(now_ts - days * 86400.0, tz=timezone.utc).strftime("%Y-%m-%d")
    per_page = min(max(limit, 10), 30)
    rows: list[dict] = []
    err_detail: str | None = None

    if gh := shutil.which("gh"):
        cmd = [
            gh,
            "search",
            "repos",
            "--sort",
            "stars",
            "--updated",
            f">={cutoff_date}",
            "--limit",
            str(per_page),
            "--json",
            "fullName,description,stargazersCount,updatedAt,url",
            "--",
            api_query,
        ]
        try:
            proc = subprocess.run(cmd, capture_output=True, text=True, timeout=15, check=False)
            if proc.returncode == 0 and proc.stdout.strip():
                rows = json.loads(proc.stdout)
            else:
                err_detail = (proc.stderr or f"gh exit {proc.returncode}").strip().splitlines()[-1]
        except (subprocess.SubprocessError, json.JSONDecodeError, OSError) as exc:
            err_detail = str(exc)

    if not rows:
        gh_q = f"{api_query} pushed:>={cutoff_date}"
        qs = urllib.parse.urlencode({"q": gh_q, "sort": "stars", "order": "desc", "per_page": str(per_page)})
        api_url = f"https://api.github.com/search/repositories?{qs}"
        try:
            data = json.loads(http_get(api_url, accept="application/vnd.github+json"))
            for repo in data.get("items") or []:
                rows.append(
                    {
                        "fullName": repo.get("full_name"),
                        "description": repo.get("description"),
                        "stargazersCount": repo.get("stargazers_count"),
                        "updatedAt": repo.get("pushed_at") or repo.get("updated_at"),
                        "url": repo.get("html_url"),
                    }
                )
            err_detail = None
        except urllib.error.HTTPError as exc:
            err_detail = f"HTTP {exc.code}"
        except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
            err_detail = str(exc)

    if not rows and err_detail:
        return SourceBatch("github", "GH", "skipped", [], int((time.monotonic() - t0) * 1000), err_detail)

    items: list[EvidenceItem] = []
    for row in rows:
        name = str(row.get("fullName") or "").strip()
        url = str(row.get("url") or "").strip()
        if not name or not url:
            continue
        desc = _WS_RE.sub(" ", str(row.get("description") or "")).strip()
        stars = float(row.get("stargazersCount") or 0)
        items.append(
            EvidenceItem(
                source="github",
                title=name,
                url=url,
                discussion_url=url,
                author=name.split("/", 1)[0],
                published_ts=parse_timestamp(row.get("updatedAt")),
                engagement=max(1.0, stars),
                snippet=desc[:240],
            )
        )
    return SourceBatch("github", "GH", "ok", items, int((time.monotonic() - t0) * 1000))


def fetch_hf(api_query: str, pos_tokens: list[str], limit: int, days: int, now_ts: float) -> SourceBatch:
    t0 = time.monotonic()
    cutoff = now_ts - days * 86400.0
    per_kind = min(max(limit, 8), 20)
    items: list[EvidenceItem] = []
    errs: list[str] = []
    token_set = set(pos_tokens)

    endpoints = (
        ("model", f"https://huggingface.co/api/models?{urllib.parse.urlencode({'search': api_query, 'sort': 'trendingScore', 'direction': '-1', 'limit': str(per_kind)})}"),
        ("space", f"https://huggingface.co/api/spaces?{urllib.parse.urlencode({'search': api_query, 'sort': 'trendingScore', 'direction': '-1', 'limit': str(per_kind)})}"),
        ("paper", f"https://huggingface.co/api/papers?{urllib.parse.urlencode({'search': api_query})}"),
        ("daily", "https://huggingface.co/api/daily_papers?limit=50"),
    )

    for kind, url in endpoints:
        try:
            data = json.loads(http_get(url))
        except urllib.error.HTTPError as exc:
            errs.append(f"{kind}: HTTP {exc.code}")
            continue
        except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
            errs.append(f"{kind}: {exc}")
            continue

        if not isinstance(data, list):
            continue
        for entry in data:
            if kind in ("model", "space"):
                eid = str(entry.get("id") or "").strip()
                if not eid:
                    continue
                ts = parse_timestamp(entry.get("createdAt"))
                trending = float(entry.get("trendingScore") or 0)
                if ts is not None and ts < cutoff and trending <= 0:
                    continue
                likes = float(entry.get("likes") or 0)
                tags = tuple(str(t) for t in (entry.get("tags") or [])[:8])
                prefix = "https://huggingface.co/spaces/" if kind == "space" else "https://huggingface.co/"
                desc = ", ".join(t for t in tags if not t.startswith("region:"))
                items.append(
                    EvidenceItem(
                        source="hf",
                        title=eid,
                        url=f"{prefix}{eid}",
                        discussion_url=f"{prefix}{eid}",
                        author=eid.split("/", 1)[0] if "/" in eid else "",
                        published_ts=ts,
                        engagement=max(1.0, likes + trending),
                        snippet=desc[:240],
                        tags=tags,
                        pin_age_floor=trending > 0,
                    )
                )
            else:
                paper = entry.get("paper") if kind == "daily" else entry
                if not isinstance(paper, dict):
                    continue
                pid = str(paper.get("id") or "").strip()
                title = _WS_RE.sub(" ", str(paper.get("title") or entry.get("title") or "")).strip()
                summary = _WS_RE.sub(" ", str(paper.get("summary") or entry.get("summary") or "")).strip()
                if not pid or not title:
                    continue
                ts = parse_timestamp(paper.get("publishedAt") or entry.get("publishedAt"))
                if ts is not None and ts < cutoff:
                    continue
                if kind == "daily" and token_set:
                    hay = set(_TOKEN_RE.findall(f"{title} {summary}".lower()))
                    if not (token_set & hay):
                        continue
                upvotes = float(paper.get("upvotes") or 0)
                cmts = float(entry.get("numComments") or 0)
                items.append(
                    EvidenceItem(
                        source="hf",
                        title=title,
                        url=f"https://arxiv.org/abs/{pid}",
                        discussion_url=f"https://huggingface.co/papers/{pid}",
                        author="",
                        published_ts=ts,
                        engagement=max(1.0, upvotes + 2.0 * cmts),
                        snippet=summary[:240],
                    )
                )

    elapsed = int((time.monotonic() - t0) * 1000)
    if not items and len(errs) == len(endpoints):
        return SourceBatch("hf", "HF", "skipped", [], elapsed, "; ".join(errs))
    return SourceBatch("hf", "HF", "ok", items, elapsed)


def fetch_lobsters(pos_tokens: list[str], limit: int, days: int, now_ts: float) -> SourceBatch:
    t0 = time.monotonic()
    cutoff = now_ts - days * 86400.0
    tag_feeds: list[str] = []
    for tok in pos_tokens:
        for tag in LOBSTERS_TAG_HINTS.get(tok, ()):
            if tag not in tag_feeds:
                tag_feeds.append(tag)
            if len(tag_feeds) >= 2:
                break
        if len(tag_feeds) >= 2:
            break

    urls = ["https://lobste.rs/hottest.json", "https://lobste.rs/newest.json"]
    urls.extend(f"https://lobste.rs/t/{tag}.json" for tag in tag_feeds)

    by_id: dict[str, dict] = {}
    errs: list[str] = []
    for url in urls:
        try:
            rows = json.loads(http_get(url))
            if isinstance(rows, list):
                for row in rows:
                    if isinstance(row, dict) and row.get("short_id"):
                        by_id.setdefault(row["short_id"], row)
        except urllib.error.HTTPError as exc:
            errs.append(f"HTTP {exc.code}")
        except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
            errs.append(str(exc))

    elapsed = int((time.monotonic() - t0) * 1000)
    if not by_id and errs:
        return SourceBatch("lobsters", "Lobsters", "skipped", [], elapsed, errs[0])

    token_set = set(pos_tokens)
    items: list[EvidenceItem] = []
    for row in by_id.values():
        ts = parse_timestamp(row.get("created_at"))
        if ts is not None and ts < cutoff:
            continue
        title = _WS_RE.sub(" ", str(row.get("title") or "")).strip()
        tags = tuple(str(t) for t in (row.get("tags") or []))
        desc = _WS_RE.sub(" ", str(row.get("description_plain") or "")).strip()
        disc_url = str(row.get("comments_url") or row.get("short_id_url") or "").strip()
        target_url = str(row.get("url") or "").strip() or disc_url
        if token_set:
            hay = set(_TOKEN_RE.findall(f"{title} {' '.join(tags)} {target_url} {desc}".lower()))
            if not (token_set & hay):
                continue
        score_val = float(row.get("score") or 0)
        cmts = float(row.get("comment_count") or 0)
        items.append(
            EvidenceItem(
                source="lobsters",
                title=title,
                url=target_url,
                discussion_url=disc_url,
                author=str(row.get("submitter_user") or ""),
                published_ts=ts,
                engagement=max(1.0, score_val + 2.0 * cmts),
                snippet=desc[:240] or ", ".join(tags),
                tags=tags,
            )
        )
        if len(items) >= limit * 2:
            break
    return SourceBatch("lobsters", "Lobsters", "ok", items, elapsed)


def fetch_arxiv(pos_tokens: list[str], limit: int, days: int, now_ts: float) -> SourceBatch:
    t0 = time.monotonic()
    terms = [t for t in pos_tokens if len(t) >= 2][:4]
    if not terms:
        return SourceBatch("arxiv", "arXiv", "skipped", [], 0, "empty query")
    if len(terms) >= 3:
        expr = f"(all:{terms[0]} AND all:{terms[1]}) OR (all:{terms[1]} AND all:{terms[2]})"
    else:
        expr = " AND ".join(f"all:{t}" for t in terms)
    qs = urllib.parse.urlencode(
        {
            "search_query": expr,
            "sortBy": "submittedDate",
            "sortOrder": "descending",
            "max_results": str(min(max(limit, 10), 25)),
        }
    )
    url = f"https://export.arxiv.org/api/query?{qs}"
    try:
        raw = http_get(url, accept="application/atom+xml,application/xml")
        root = ET.fromstring(raw)
    except urllib.error.HTTPError as exc:
        return SourceBatch("arxiv", "arXiv", "skipped", [], int((time.monotonic() - t0) * 1000), f"HTTP {exc.code}")
    except (urllib.error.URLError, TimeoutError, OSError, ET.ParseError) as exc:
        return SourceBatch("arxiv", "arXiv", "skipped", [], int((time.monotonic() - t0) * 1000), str(exc))

    ns = {"a": "http://www.w3.org/2005/Atom", "arxiv": "http://arxiv.org/schemas/atom"}
    cutoff = now_ts - days * 86400.0
    items: list[EvidenceItem] = []
    for entry in root.findall("a:entry", ns):
        ts = parse_timestamp(entry.findtext("a:published", namespaces=ns))
        if ts is not None and ts < cutoff:
            continue
        title = _WS_RE.sub(" ", entry.findtext("a:title", namespaces=ns) or "").strip()
        summary = _WS_RE.sub(" ", entry.findtext("a:summary", namespaces=ns) or "").strip()
        aid_url = (entry.findtext("a:id", namespaces=ns) or "").strip()
        if not title or not aid_url:
            continue
        cat_el = entry.find("arxiv:primary_category", ns)
        cat = cat_el.attrib.get("term", "") if cat_el is not None else ""
        authors = [
            (a.findtext("a:name", namespaces=ns) or "").strip()
            for a in entry.findall("a:author", ns)[:3]
        ]
        items.append(
            EvidenceItem(
                source="arxiv",
                title=title,
                url=aid_url,
                discussion_url=aid_url,
                author=", ".join(a for a in authors if a),
                published_ts=ts,
                engagement=1.0,
                snippet=summary[:240],
                tags=(cat,) if cat else (),
            )
        )
    return SourceBatch("arxiv", "arXiv", "ok", items, int((time.monotonic() - t0) * 1000))


def fetch_reddit(
    api_query: str,
    subreddits: list[str],
    limit: int,
    days: int,
    now_ts: float,
) -> SourceBatch:
    t0 = time.monotonic()
    t_window = "day" if days <= 1 else "week" if days <= 7 else "month" if days <= 31 else "year" if days <= 365 else "all"
    per_sub = min(max(limit, 10), 25)
    targets: list[str]
    if subreddits:
        targets = [
            f"https://www.reddit.com/r/{urllib.parse.quote(sub.lstrip('r/'))}/search.json?"
            + urllib.parse.urlencode({"q": api_query, "restrict_sr": "1", "sort": "top", "t": t_window, "limit": str(per_sub)})
            for sub in subreddits[:4]
        ]
    else:
        targets = [
            "https://www.reddit.com/search.json?"
            + urllib.parse.urlencode({"q": api_query, "sort": "top", "t": t_window, "limit": str(per_sub)})
        ]

    cutoff = now_ts - days * 86400.0
    items: list[EvidenceItem] = []
    errs: list[str] = []

    for url in targets:
        try:
            payload = json.loads(http_get(url))
        except urllib.error.HTTPError as exc:
            errs.append(f"HTTP {exc.code}")
            continue
        except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
            errs.append(str(exc))
            continue

        children = ((payload.get("data") or {}).get("children") or []) if isinstance(payload, dict) else []
        for child in children:
            post = child.get("data") if isinstance(child, dict) else None
            if not isinstance(post, dict):
                continue
            ts = parse_timestamp(post.get("created_utc"))
            if ts is not None and ts < cutoff:
                continue
            title = _WS_RE.sub(" ", str(post.get("title") or "")).strip()
            permalink = str(post.get("permalink") or "").strip()
            disc_url = f"https://www.reddit.com{permalink}" if permalink else str(post.get("url") or "")
            target_url = str(post.get("url_overridden_by_dest") or post.get("url") or disc_url).strip()
            if not title or not disc_url:
                continue
            score_val = float(post.get("score") or 0)
            cmts = float(post.get("num_comments") or 0)
            sub_name = str(post.get("subreddit") or "")
            selftext = _WS_RE.sub(" ", str(post.get("selftext") or "")).strip()
            items.append(
                EvidenceItem(
                    source="reddit",
                    title=title,
                    url=target_url,
                    discussion_url=disc_url,
                    author=str(post.get("author") or ""),
                    published_ts=ts,
                    engagement=max(1.0, score_val + 2.0 * cmts),
                    snippet=selftext[:240] or (f"r/{sub_name}" if sub_name else ""),
                    tags=(sub_name,) if sub_name else (),
                )
            )

    elapsed = int((time.monotonic() - t0) * 1000)
    if not items and errs:
        return SourceBatch("reddit", "Reddit", "skipped", [], elapsed, errs[0])
    return SourceBatch("reddit", "Reddit", "ok", items, elapsed)


def cluster_and_rank(
    items: list[EvidenceItem],
    query: str,
    days: int,
    limit: int,
    now_ts: float,
) -> list[Cluster]:
    """Merge cross-platform items by canonical URL or exact title and score with BM25 * corroboration * log1p(eng) * decay."""
    if not items:
        return []

    pos_tokens, neg_tokens, _, phrases = parse_query_terms(query)
    neg_set = set(neg_tokens)

    groups: dict[str, list[EvidenceItem]] = defaultdict(list)
    title_index: dict[str, str] = {}

    for item in items:
        canon_url, ckey = canonicalize_url(item.url or item.discussion_url)
        norm_title = _WS_RE.sub(" ", _TITLE_PREFIX_RE.sub("", item.title.lower())).strip()
        norm_title = re.sub(r"[^a-z0-9 ]+", "", norm_title).strip()
        is_discussion_only = (item.url == item.discussion_url) or ckey.startswith("x:")
        if len(norm_title) >= 24 and len(norm_title.split()) >= 4 and is_discussion_only and norm_title in title_index:
            ckey = title_index[norm_title]
        elif len(norm_title) >= 24 and len(norm_title.split()) >= 4:
            title_index.setdefault(norm_title, ckey)
        groups[ckey].append(item)

    # Pre-build token frequencies for BM25 across all merged clusters.
    cluster_docs: list[tuple[str, list[EvidenceItem], list[str], str]] = []
    df: Counter[str] = Counter()
    total_len = 0

    for ckey, grp in groups.items():
        combined_text = " ".join(
            f"{it.title} {it.snippet} {' '.join(it.tags)} {it.url}" for it in grp
        ).lower()
        doc_tokens = _TOKEN_RE.findall(combined_text)
        expanded = list(doc_tokens)
        for tok in doc_tokens:
            if "-" in tok or "." in tok or "_" in tok:
                expanded.extend(p for p in re.split(r"[-._]+", tok) if len(p) >= 2)
        if neg_set and (neg_set & set(expanded)):
            continue
        total_len += len(expanded)
        for term in set(pos_tokens):
            if term in expanded:
                df[term] += 1
        cluster_docs.append((ckey, grp, expanded, combined_text))

    n_docs = len(cluster_docs)
    if n_docs == 0:
        return []
    avg_dl = max(1.0, total_len / n_docs)
    k1 = 1.5
    b = 0.75
    half_life = max(1.0, days / 2.0)

    ranked: list[Cluster] = []
    for ckey, grp, doc_tokens, combined_text in cluster_docs:
        tf = Counter(doc_tokens)
        dl = max(1, len(doc_tokens))
        if pos_tokens:
            bm25 = 0.0
            matched_terms = 0
            for term in pos_tokens:
                freq = tf.get(term, 0)
                if freq == 0:
                    continue
                matched_terms += 1
                idf = math.log(1.0 + (n_docs - df[term] + 0.5) / (df[term] + 0.5))
                bm25 += idf * (freq * (k1 + 1.0)) / (freq + k1 * (1.0 - b + b * dl / avg_dl))
            if bm25 <= 0.0:
                continue
            if len(pos_tokens) >= 2:
                bm25 *= (matched_terms / len(pos_tokens)) ** 1.75
            if any(p in combined_text for p in phrases):
                bm25 *= 1.25
        else:
            bm25 = 1.0

        src_set = {it.source for it in grp}
        badges_unsorted = {BADGE_MAP[s] for s in src_set if s in BADGE_MAP}
        badges = tuple(b_name for b_name in BADGE_ORDER if b_name in badges_unsorted)
        corroboration = 1.0 + 0.65 * max(0, len(badges) - 1)

        per_source_eng: dict[str, list[float]] = defaultdict(list)
        ages: list[float] = []
        for it in grp:
            per_source_eng[it.source].append(it.engagement)
            if it.published_ts is not None:
                age = max(0.0, (now_ts - it.published_ts) / 86400.0)
                if it.pin_age_floor:
                    age = min(age, float(days) * 0.5)
                ages.append(age)

        engagement = sum(max(vals) + 0.5 * (len(vals) - 1) for vals in per_source_eng.values())
        age_days = min(ages) if ages else float(days) * 0.5
        time_decay = math.exp(-math.log(2.0) * age_days / half_life)
        score = corroboration * bm25 * math.log1p(engagement) * time_decay

        rep = max(
            grp,
            key=lambda it: (
                0 if it.source == "knitter" else 1,
                len(it.title),
                it.engagement,
            ),
        )
        canon_url, _ = canonicalize_url(rep.url or rep.discussion_url)
        best_snippet = max((it.snippet for it in grp if it.snippet), key=len, default="")
        local_imgs = tuple(dict.fromkeys(p for it in grp for p in it.local_images))
        seen_ev: dict[str, str] = {}
        for it in grp:
            for u in (it.discussion_url, it.url):
                if not u:
                    continue
                cu, _ = canonicalize_url(u)
                if cu != canon_url and cu not in seen_ev:
                    seen_ev[cu] = u
        ev_urls = tuple(seen_ev.values())[:4]

        ranked.append(
            Cluster(
                canonical_key=ckey,
                canonical_url=canon_url,
                title=rep.title,
                snippet=best_snippet[:150],
                badges=badges,
                sources=tuple(sorted(src_set)),
                items=grp,
                age_days=round(age_days, 2),
                engagement=round(engagement, 1),
                bm25=round(bm25, 3),
                corroboration=round(corroboration, 2),
                score=round(score, 4),
                local_images=local_imgs,
                evidence_urls=ev_urls,
            )
        )

    ranked.sort(key=lambda c: (-c.score, -len(c.badges), -c.engagement, c.age_days))
    return ranked[:limit]


def format_markdown(query: str, days: int, batches: list[SourceBatch], clusters: list[Cluster]) -> str:
    """Emit a compact Markdown digest calibrated to stay under ~800 tokens."""
    parts: list[str] = []
    for b in batches:
        if b.status == "ok":
            parts.append(f"{b.label}({len(b.items)})")
        elif b.status == "local-cache":
            parts.append(f"{b.label}({len(b.items)},cached)")
        else:
            reason = (b.error or b.status)[:36]
            parts.append(f"{b.label}(skip:{reason})")

    q_label = query if query else "(handles-only)"
    lines = [
        f"## Social Pulse: {q_label} ({days}d window)",
        "Sources: " + ", ".join(parts),
        "",
    ]
    if not clusters:
        lines.append("No matching results within window.")
        return "\n".join(lines)

    for idx, cl in enumerate(clusters, 1):
        badge_str = "+".join(cl.badges)
        age_str = f"{cl.age_days:.1f}d" if cl.age_days >= 0.1 else "<0.1d"
        lines.append(
            f"{idx}. [{badge_str}] {cl.title} (score={cl.score:.2f}, eng={int(cl.engagement)}, age={age_str})"
        )
        link_line = f"   {cl.canonical_url}"
        if cl.evidence_urls:
            link_line += " | via: " + ", ".join(cl.evidence_urls[:2])
        lines.append(link_line)
        if cl.snippet:
            lines.append(f"   {cl.snippet}")
        if cl.local_images:
            lines.append("   imgs: " + ", ".join(cl.local_images[:3]))
    return "\n".join(lines)


def run_pulse(
    query: str,
    sources: list[str],
    handles: list[str],
    subreddits: list[str],
    pull_images: pathlib.Path | None,
    days: int,
    limit: int,
    now_ts: float | None = None,
) -> dict:
    ts_now = now_ts if now_ts is not None else time.time()
    pos_tokens, _, api_query, _ = parse_query_terms(query)
    per_source_limit = min(max(limit, 10), 25)
    batches: list[SourceBatch] = []

    def dispatch(src: str) -> SourceBatch:
        if src == "knitter":
            return fetch_knitter(query, handles, per_source_limit, days, pull_images, ts_now)
        if not api_query:
            return SourceBatch(src, BADGE_MAP[src], "skipped", [], 0, "requires --query")
        if src == "hn":
            return fetch_hn(api_query, per_source_limit, days, ts_now)
        if src == "github":
            return fetch_github(api_query, per_source_limit, days, ts_now)
        if src == "hf":
            return fetch_hf(api_query, pos_tokens, per_source_limit, days, ts_now)
        if src == "lobsters":
            return fetch_lobsters(pos_tokens, per_source_limit, days, ts_now)
        if src == "arxiv":
            return fetch_arxiv(pos_tokens, per_source_limit, days, ts_now)
        if src == "reddit":
            return fetch_reddit(api_query, subreddits, per_source_limit, days, ts_now)
        return SourceBatch(src, src, "skipped", [], 0, "unknown source")

    with concurrent.futures.ThreadPoolExecutor(max_workers=min(len(sources), 7)) as pool:
        future_map = {pool.submit(dispatch, src): src for src in sources}
        by_src: dict[str, SourceBatch] = {}
        for fut in concurrent.futures.as_completed(future_map):
            src = future_map[fut]
            try:
                by_src[src] = fut.result()
            except (OSError, ValueError, RuntimeError) as exc:
                by_src[src] = SourceBatch(src, BADGE_MAP.get(src, src), "skipped", [], 0, str(exc))
        batches = [by_src[src] for src in sources]

    pooled = [item for batch in batches for item in batch.items]
    clusters = cluster_and_rank(pooled, query, days, limit, ts_now)

    return {
        "query": query,
        "days": days,
        "generated_at": datetime.fromtimestamp(ts_now, tz=timezone.utc).isoformat(),
        "sources": [
            {
                "source": b.source,
                "label": b.label,
                "status": b.status,
                "count": len(b.items),
                "elapsed_ms": b.elapsed_ms,
                "error": b.error,
            }
            for b in batches
        ],
        "batches": batches,
        "clusters": clusters,
    }


def _split_csv_flags(values: list[str]) -> list[str]:
    out: list[str] = []
    for raw in values:
        for part in raw.split(","):
            cleaned = part.strip()
            if cleaned and cleaned not in out:
                out.append(cleaned)
    return out


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        prog="social_pulse",
        description="Parallel multi-source social & technical signal triangulation.",
    )
    parser.add_argument("--query", default="", help="Search query or knitter boolean expression")
    parser.add_argument(
        "--sources",
        default="auto",
        help="Comma-separated sources or 'auto' (knitter,hn,github,hf,reddit,lobsters,arxiv)",
    )
    parser.add_argument("--knitter-handles", action="append", default=[], help="X handle(s) for knitter -u")
    parser.add_argument("--pull-images", type=pathlib.Path, help="Pass --images <dir> to knitter")
    parser.add_argument("--subreddits", action="append", default=[], help="Comma-separated subreddits")
    parser.add_argument("--days", type=int, default=14, help="Lookback window in days (default: 14)")
    parser.add_argument("--limit", type=int, default=20, help="Max ranked clusters (default: 20)")
    parser.add_argument("--format", choices=("md", "json"), default="md", help="Output format")
    args = parser.parse_args(argv)

    handles = _split_csv_flags(args.knitter_handles)
    subreddits = _split_csv_flags(args.subreddits)
    if not args.query.strip() and not handles:
        parser.error("provide --query or --knitter-handles")
    if args.days < 1 or args.limit < 1:
        parser.error("--days and --limit must be >= 1")

    if args.sources.strip().lower() == "auto":
        sources = list(ALL_SOURCES)
    else:
        sources = [s.lower() for s in _split_csv_flags([args.sources])]
        unknown = [s for s in sources if s not in ALL_SOURCES]
        if unknown:
            parser.error(f"unknown sources: {', '.join(unknown)}")

    result = run_pulse(
        query=args.query.strip(),
        sources=sources,
        handles=handles,
        subreddits=subreddits,
        pull_images=args.pull_images,
        days=args.days,
        limit=args.limit,
    )

    if args.format == "json":
        serializable = {
            "query": result["query"],
            "days": result["days"],
            "generated_at": result["generated_at"],
            "sources": result["sources"],
            "clusters": [
                {
                    **{k: v for k, v in asdict(cl).items() if k != "items"},
                    "item_count": len(cl.items),
                    "items": [asdict(it) for it in cl.items],
                }
                for cl in result["clusters"]
            ],
        }
        print(json.dumps(serializable, indent=2))
    else:
        print(format_markdown(result["query"], result["days"], result["batches"], result["clusters"]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
