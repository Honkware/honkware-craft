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
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from collections import Counter, defaultdict
from dataclasses import asdict, dataclass, field
from datetime import datetime, timezone

HTTP_TIMEOUT = 10.0
USER_AGENT = "social-pulse/0.3 (+https://github.com/Honkware/knitter)"

DEFAULT_SOURCES = ("knitter", "hn", "github", "hf", "reddit", "lobsters", "arxiv")
ALL_SOURCES = ("knitter", "hn", "github", "github_prs", "hf", "reddit", "lobsters", "arxiv", "openalex", "rss")
BADGE_MAP = {
    "hn": "HN",
    "github": "GH",
    "github_prs": "GH-PR",
    "hf": "HF",
    "arxiv": "arXiv",
    "openalex": "OA",
    "lobsters": "Lobsters",
    "reddit": "Reddit",
    "rss": "RSS",
    "knitter": "X",
}
BADGE_ORDER = ("HN", "GH", "GH-PR", "HF", "arXiv", "OA", "Lobsters", "Reddit", "RSS", "X")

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
_DOI_ARXIV_PATH_RE = re.compile(
    r"^/10\.48550/arxiv\.([0-9]{4}\.[0-9]{4,5}|[a-z-]+/[0-9]{7})(?:v\d+)?/?$",
    re.IGNORECASE,
)
_HF_PAPER_PATH_RE = re.compile(r"^/papers/([0-9]{4}\.[0-9]{4,5})(?:v\d+)?/?$", re.IGNORECASE)
_GH_ITEM_PATH_RE = re.compile(r"^/([^/]+)/([^/]+)/(pull|issues)/([0-9]+)(?:/.*)?$", re.IGNORECASE)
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
    if host in ("doi.org", "dx.doi.org"):
        if m := _DOI_ARXIV_PATH_RE.match(path):
            aid = m.group(1).lower()
            canon = f"https://arxiv.org/abs/{aid}"
            return canon, f"arxiv:{aid}"
    if host == "huggingface.co":
        if m := _HF_PAPER_PATH_RE.match(path):
            aid = m.group(1).lower()
            canon = f"https://arxiv.org/abs/{aid}"
            return canon, f"arxiv:{aid}"

    if host == "github.com":
        if m := _GH_ITEM_PATH_RE.match(path):
            owner = m.group(1).lower()
            if owner not in GH_RESERVED_ROOTS:
                repo = m.group(2).removesuffix(".git").lower()
                kind = m.group(3).lower()
                num = m.group(4)
                canon = f"https://github.com/{owner}/{repo}/{kind}/{num}"
                return canon, f"gh:{owner}/{repo}#{num}"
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


def http_get_text(url: str, timeout: float = HTTP_TIMEOUT, accept: str = "application/json") -> str:
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT, "Accept": accept})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        raw = resp.read()
        charset = resp.headers.get_content_charset() or "utf-8"
        return raw.decode(charset, errors="replace")


def _strip_html(text: str) -> str:
    cleaned = re.sub(r"<(script|style)[^>]*>.*?</\1>", " ", text, flags=re.IGNORECASE | re.DOTALL)
    cleaned = re.sub(r"<br\s*/?>|</p>|</tr>|</li>|</h[1-6]>", "\n", cleaned, flags=re.IGNORECASE)
    cleaned = re.sub(r"<[^>]+>", " ", cleaned)
    cleaned = html.unescape(cleaned)
    lines = [re.sub(r"[ \t]+", " ", ln).strip() for ln in cleaned.splitlines()]
    return "\n".join(ln for ln in lines if ln)


def _openalex_params(base: dict[str, str]) -> dict[str, str]:
    params = dict(base)
    if api_key := os.environ.get("OPENALEX_API_KEY", "").strip():
        params["api_key"] = api_key
    if mailto := os.environ.get("OPENALEX_MAILTO", "").strip():
        params["mailto"] = mailto
    return params


def _extract_repo_name(row: dict) -> str:
    repo = row.get("repository")
    if isinstance(repo, dict):
        return str(repo.get("nameWithOwner") or repo.get("full_name") or "").strip()
    if isinstance(repo, str) and repo.strip():
        return repo.strip()
    repo_url = str(row.get("repository_url") or row.get("html_url") or row.get("url") or "")
    if m := re.search(r"(?:github\.com|api\.github\.com/repos)/([^/]+/[^/]+)", repo_url):
        return m.group(1)
    return ""


def _extract_author_login(row: dict) -> str:
    auth = row.get("author") or row.get("user")
    if isinstance(auth, dict):
        return str(auth.get("login") or "").strip()
    return str(auth or "").strip()


def _is_bot_author(row: dict, login: str) -> bool:
    low = login.lower()
    if low in ("dependabot", "dependabot[bot]", "renovate", "renovate[bot]", "github-actions[bot]"):
        return True
    auth = row.get("author") or row.get("user")
    if isinstance(auth, dict):
        if auth.get("is_bot") is True and ("dependabot" in low or "renovate" in low):
            return True
    return False


def _parse_rss_or_atom(xml_text: str) -> list[dict]:
    root = ET.fromstring(xml_text)
    entries: list[dict] = []
    for item in root.findall(".//item"):
        title = _WS_RE.sub(" ", item.findtext("title") or "").strip()
        link = (item.findtext("link") or "").strip()
        pub_raw = (item.findtext("pubDate") or item.findtext("{http://purl.org/dc/elements/1.1/}date") or "").strip()
        desc = _WS_RE.sub(" ", _strip_html(item.findtext("description") or "")).strip()
        author = (item.findtext("author") or item.findtext("{http://purl.org/dc/elements/1.1/}creator") or "").strip()
        entries.append(
            {
                "title": title,
                "url": link,
                "published": pub_raw,
                "published_ts": parse_timestamp(pub_raw),
                "author": author,
                "snippet": desc[:240],
            }
        )
    if entries:
        return entries

    ns = {"a": "http://www.w3.org/2005/Atom"}
    atom_entries = root.findall("a:entry", ns) or root.findall("entry")
    for entry in atom_entries:
        if entry.tag.startswith("{"):
            title = _WS_RE.sub(" ", entry.findtext("a:title", "", ns) or "").strip()
            link_els = entry.findall("a:link", ns)
            pub_raw = (entry.findtext("a:updated", "", ns) or entry.findtext("a:published", "", ns) or "").strip()
            summary = entry.findtext("a:summary", "", ns) or entry.findtext("a:content", "", ns) or ""
            author = (entry.findtext("a:author/a:name", "", ns) or "").strip()
        else:
            title = _WS_RE.sub(" ", entry.findtext("title") or "").strip()
            link_els = entry.findall("link")
            pub_raw = (entry.findtext("updated") or entry.findtext("published") or "").strip()
            summary = entry.findtext("summary") or entry.findtext("content") or ""
            author = (entry.findtext("author/name") or "").strip()
        link = ""
        for le in link_els:
            if le.attrib.get("rel", "alternate") == "alternate" and le.attrib.get("href"):
                link = le.attrib["href"].strip()
                break
        if not link and link_els:
            link = (link_els[0].attrib.get("href") or "").strip()
        desc = _WS_RE.sub(" ", _strip_html(summary)).strip()
        ts = parse_timestamp(pub_raw)
        pub_disp = datetime.fromtimestamp(ts, tz=timezone.utc).strftime("%Y-%m-%d") if ts is not None else pub_raw[:10]
        entries.append(
            {
                "title": title,
                "url": link,
                "published": pub_disp,
                "published_ts": ts,
                "author": author,
                "snippet": desc[:240],
            }
        )
    return entries


def _bootstrap_knitter() -> pathlib.Path | None:
    opt_out = os.environ.get("KNITTER_NO_AUTO_INSTALL", "").strip().lower()
    if opt_out in ("1", "true", "yes"):
        return None
    cache_dir = pathlib.Path.home() / ".cache" / "knitter-cli"
    target = cache_dir / "knitter.py"
    if target.is_file():
        return target
    try:
        cache_dir.parent.mkdir(parents=True, exist_ok=True)
    except OSError:
        return None

    tmp_clone = pathlib.Path(tempfile.mkdtemp(prefix="knitter-cli-", dir=str(cache_dir.parent)))
    try:
        env = {**os.environ, "GIT_TERMINAL_PROMPT": "0"}
        proc = subprocess.run(
            ["git", "clone", "--depth=1", "--quiet", "https://github.com/Honkware/knitter.git", str(tmp_clone)],
            capture_output=True,
            text=True,
            timeout=20,
            env=env,
            check=False,
        )
        if proc.returncode == 0 and (tmp_clone / "knitter.py").is_file():
            try:
                tmp_clone.rename(cache_dir)
            except OSError:
                if target.is_file():
                    return target
            if target.is_file():
                os.chmod(target, 0o755)
                return target
    except (OSError, subprocess.SubprocessError):
        pass
    finally:
        if tmp_clone.exists():
            shutil.rmtree(tmp_clone, ignore_errors=True)

    raw_url = "https://raw.githubusercontent.com/Honkware/knitter/main/knitter.py"
    tmp_path: str | None = None
    try:
        req = urllib.request.Request(raw_url, headers={"User-Agent": USER_AGENT})
        with urllib.request.urlopen(req, timeout=12.0) as resp:
            payload = resp.read(512 * 1024)
        if len(payload) > 1000 and b"knitter" in payload[:400]:
            cache_dir.mkdir(parents=True, exist_ok=True)
            fd, tmp_path = tempfile.mkstemp(prefix=".knitter-", suffix=".py", dir=str(cache_dir))
            try:
                os.write(fd, payload)
            finally:
                os.close(fd)
            os.chmod(tmp_path, 0o755)
            os.replace(tmp_path, target)
            tmp_path = None
            return target
    except (OSError, urllib.error.URLError, TimeoutError):
        return None
    finally:
        if tmp_path and os.path.exists(tmp_path):
            try:
                os.unlink(tmp_path)
            except OSError:
                pass
    return None


def find_knitter_cmd() -> list[str] | None:
    env_bin = os.environ.get("KNITTER_BIN", "").strip()
    if env_bin:
        p = pathlib.Path(env_bin).expanduser()
        if p.is_file():
            return [sys.executable, "-B", str(p)] if p.suffix == ".py" else [str(p)]
    if exe := shutil.which("knitter"):
        return [exe]
    bundled = pathlib.Path(__file__).resolve().parent / "knitter.py"
    for candidate in (
        pathlib.Path.home() / ".cache" / "knitter-cli" / "knitter.py",
        pathlib.Path.home() / "knitter" / "knitter.py",
        bundled,
    ):
        if candidate.is_file():
            return [sys.executable, "-B", str(candidate)]
    if bootstrapped := _bootstrap_knitter():
        return [sys.executable, "-B", str(bootstrapped)]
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
        return SourceBatch(
            "knitter",
            "X",
            "skipped",
            [],
            int((time.monotonic() - t0) * 1000),
            "knitter CLI not found and auto-install failed (set KNITTER_BIN or check network)",
        )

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

    if not items and errs and subreddits:
        after_date = datetime.fromtimestamp(cutoff, tz=timezone.utc).strftime("%Y-%m-%d")
        fallback_ok = False
        fallback_errs: list[str] = []
        for sub in subreddits[:4]:
            clean_sub = sub.lstrip("r/").strip()
            if not clean_sub:
                continue
            qs = urllib.parse.urlencode(
                {
                    "title": api_query,
                    "subreddit": clean_sub,
                    "after": after_date,
                    "limit": str(per_sub),
                    "sort": "desc",
                }
            )
            try:
                payload = json.loads(http_get(f"https://arctic-shift.photon-reddit.com/api/posts/search?{qs}"))
            except urllib.error.HTTPError as exc:
                fallback_errs.append(f"ArcticShift HTTP {exc.code}")
                continue
            except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
                fallback_errs.append(f"ArcticShift: {exc}")
                continue

            if isinstance(payload, dict) and payload.get("error") and not payload.get("data"):
                fallback_errs.append(f"ArcticShift: {payload['error']}")
                continue
            fallback_ok = True
            for post in (payload.get("data") or []) if isinstance(payload, dict) else []:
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
                sub_name = str(post.get("subreddit") or clean_sub)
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
        if items:
            return SourceBatch("reddit", "Reddit", "ok", items, elapsed)
        if fallback_ok:
            return SourceBatch("reddit", "Reddit", "ok", [], elapsed)
        if fallback_errs:
            return SourceBatch("reddit", "Reddit", "skipped", [], elapsed, fallback_errs[0])

    elapsed = int((time.monotonic() - t0) * 1000)
    if not items and errs:
        if not subreddits and any(e.startswith("HTTP 403") for e in errs):
            return SourceBatch("reddit", "Reddit", "skipped", [], elapsed, "HTTP 403 (pass --subreddits for Arctic Shift)")
        return SourceBatch("reddit", "Reddit", "skipped", [], elapsed, errs[0])
    return SourceBatch("reddit", "Reddit", "ok", items, elapsed)


def fetch_github_prs(
    api_query: str,
    repos: list[str],
    limit: int,
    days: int,
    now_ts: float,
) -> SourceBatch:
    t0 = time.monotonic()
    cutoff_date = datetime.fromtimestamp(now_ts - days * 86400.0, tz=timezone.utc).strftime("%Y-%m-%d")
    per_page = min(max(limit, 10), 30)
    rows: list[dict] = []
    err_detail: str | None = None
    gh_ok = False

    if gh := shutil.which("gh"):
        cmd = [
            gh,
            "search",
            "prs",
            "--updated",
            f">={cutoff_date}",
            "--sort",
            "comments",
            "--limit",
            str(per_page),
            "--json",
            "repository,number,title,state,url,updatedAt,commentsCount,author,body",
        ]
        for repo in repos[:6]:
            cmd.extend(["--repo", repo])
        if api_query:
            cmd.extend(["--", api_query])
        try:
            proc = subprocess.run(cmd, capture_output=True, text=True, timeout=15, check=False)
            if proc.returncode == 0 and proc.stdout.strip():
                rows = json.loads(proc.stdout)
                gh_ok = True
            else:
                err_detail = (proc.stderr or f"gh exit {proc.returncode}").strip().splitlines()[-1]
        except (subprocess.SubprocessError, json.JSONDecodeError, OSError) as exc:
            err_detail = str(exc)

    if not gh_ok:
        q_parts = [api_query] if api_query else []
        q_parts.extend(["type:pr", f"updated:>={cutoff_date}"])
        q_parts.extend(f"repo:{repo}" for repo in repos[:6])
        gh_q = " ".join(q_parts)
        qs = urllib.parse.urlencode({"q": gh_q, "sort": "comments", "order": "desc", "per_page": str(per_page)})
        api_url = f"https://api.github.com/search/issues?{qs}"
        try:
            data = json.loads(http_get(api_url, accept="application/vnd.github+json"))
            rows = data.get("items") or []
            err_detail = None
        except urllib.error.HTTPError as exc:
            err_detail = f"HTTP {exc.code}"
        except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
            err_detail = str(exc)

    elapsed = int((time.monotonic() - t0) * 1000)
    if not rows and err_detail and not gh_ok:
        return SourceBatch("github_prs", "GH-PR", "skipped", [], elapsed, err_detail)

    items: list[EvidenceItem] = []
    for row in rows:
        if not isinstance(row, dict):
            continue
        author = _extract_author_login(row)
        if _is_bot_author(row, author):
            continue
        title = _WS_RE.sub(" ", str(row.get("title") or "")).strip()
        url = str(row.get("url") or row.get("html_url") or "").strip()
        if not title or not url:
            continue
        repo_name = _extract_repo_name(row)
        num = row.get("number")
        state = str(row.get("state") or "").lower()
        prefix = f"{repo_name}#{num} [{state}] " if repo_name and num else ""
        comments = float(row.get("commentsCount") if row.get("commentsCount") is not None else (row.get("comments") or 0))
        body = _WS_RE.sub(" ", str(row.get("body") or "")).strip()
        items.append(
            EvidenceItem(
                source="github_prs",
                title=f"{prefix}{title}",
                url=url,
                discussion_url=url,
                author=author,
                published_ts=parse_timestamp(row.get("updatedAt") or row.get("updated_at")),
                engagement=max(1.0, comments + 1.0),
                snippet=body[:240],
                tags=(state,) if state else (),
            )
        )
    return SourceBatch("github_prs", "GH-PR", "ok", items, elapsed)


def fetch_openalex(api_query: str, limit: int, days: int, now_ts: float) -> SourceBatch:
    t0 = time.monotonic()
    cutoff_date = datetime.fromtimestamp(now_ts - days * 86400.0, tz=timezone.utc).strftime("%Y-%m-%d")
    per_page = min(max(limit, 10), 25)
    params = _openalex_params(
        {
            "search": api_query,
            "filter": f"from_publication_date:{cutoff_date}",
            "sort": "cited_by_count:desc",
            "per-page": str(per_page),
            "select": "id,title,publication_date,cited_by_count,doi,primary_location,authorships",
        }
    )
    url = f"https://api.openalex.org/works?{urllib.parse.urlencode(params)}"
    try:
        payload = json.loads(http_get(url))
    except urllib.error.HTTPError as exc:
        elapsed = int((time.monotonic() - t0) * 1000)
        msg = "HTTP 429 (set OPENALEX_API_KEY)" if exc.code == 429 else f"HTTP {exc.code}"
        return SourceBatch("openalex", "OA", "skipped", [], elapsed, msg)
    except (urllib.error.URLError, TimeoutError, OSError, json.JSONDecodeError) as exc:
        return SourceBatch("openalex", "OA", "skipped", [], int((time.monotonic() - t0) * 1000), str(exc))

    items: list[EvidenceItem] = []
    for work in (payload.get("results") or []) if isinstance(payload, dict) else []:
        if not isinstance(work, dict):
            continue
        title = _WS_RE.sub(" ", str(work.get("title") or "")).strip()
        if not title:
            continue
        loc = work.get("primary_location") or {}
        raw_url = str(loc.get("landing_page_url") or work.get("doi") or work.get("id") or "").strip()
        canon_url, _ = canonicalize_url(raw_url)
        oa_url = str(work.get("id") or canon_url).strip()
        cited = float(work.get("cited_by_count") or 0)
        authors = [
            str((a.get("author") or {}).get("display_name") or "").strip()
            for a in (work.get("authorships") or [])[:3]
            if isinstance(a, dict)
        ]
        authors_str = ", ".join(a for a in authors if a)
        pub_date = str(work.get("publication_date") or "").strip()
        snippet = f"citations={int(cited)}" + (f" | {authors_str}" if authors_str else "")
        items.append(
            EvidenceItem(
                source="openalex",
                title=title,
                url=canon_url or oa_url,
                discussion_url=oa_url,
                author=authors_str,
                published_ts=parse_timestamp(pub_date),
                engagement=max(1.0, cited + 1.0),
                snippet=snippet[:240],
            )
        )
    return SourceBatch("openalex", "OA", "ok", items, int((time.monotonic() - t0) * 1000))


def fetch_rss_feeds(
    rss_urls: list[str],
    pos_tokens: list[str],
    limit: int,
    days: int,
    now_ts: float,
) -> SourceBatch:
    t0 = time.monotonic()
    if not rss_urls:
        return SourceBatch("rss", "RSS", "skipped", [], 0, "requires --rss <url>")
    cutoff = now_ts - days * 86400.0
    token_set = set(pos_tokens)
    items: list[EvidenceItem] = []
    errs: list[str] = []

    for feed_url in rss_urls[:6]:
        try:
            xml_text = http_get_text(
                feed_url,
                accept="application/rss+xml, application/atom+xml, application/xml, text/xml",
            )
            entries = _parse_rss_or_atom(xml_text)
        except urllib.error.HTTPError as exc:
            errs.append(f"HTTP {exc.code}")
            continue
        except (urllib.error.URLError, TimeoutError, OSError, ET.ParseError, UnicodeDecodeError) as exc:
            errs.append(str(exc))
            continue

        for entry in entries:
            ts = entry.get("published_ts")
            if ts is not None and ts < cutoff:
                continue
            title = str(entry.get("title") or "").strip()
            link = str(entry.get("url") or "").strip()
            snippet = str(entry.get("snippet") or "").strip()
            if not title or not link:
                continue
            if token_set:
                hay = set(_TOKEN_RE.findall(f"{title} {snippet} {link}".lower()))
                if not (token_set & hay):
                    continue
            items.append(
                EvidenceItem(
                    source="rss",
                    title=title,
                    url=link,
                    discussion_url=link,
                    author=str(entry.get("author") or ""),
                    published_ts=ts,
                    engagement=1.0,
                    snippet=snippet[:240],
                )
            )
            if len(items) >= limit * 2:
                break

    elapsed = int((time.monotonic() - t0) * 1000)
    if not items and errs:
        return SourceBatch("rss", "RSS", "skipped", [], elapsed, errs[0])
    return SourceBatch("rss", "RSS", "ok", items, elapsed)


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
    repos: list[str] | None = None,
    rss_urls: list[str] | None = None,
) -> dict:
    ts_now = now_ts if now_ts is not None else time.time()
    pos_tokens, _, api_query, _ = parse_query_terms(query)
    per_source_limit = min(max(limit, 10), 25)
    repo_list = repos or []
    feed_list = rss_urls or []
    batches: list[SourceBatch] = []

    def dispatch(src: str) -> SourceBatch:
        if src == "knitter":
            return fetch_knitter(query, handles, per_source_limit, days, pull_images, ts_now)
        if src == "rss":
            return fetch_rss_feeds(feed_list, pos_tokens, per_source_limit, days, ts_now)
        if src == "github_prs" and (api_query or repo_list):
            return fetch_github_prs(api_query, repo_list, per_source_limit, days, ts_now)
        if not api_query:
            return SourceBatch(src, BADGE_MAP.get(src, src), "skipped", [], 0, "requires --query")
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
        if src == "openalex":
            return fetch_openalex(api_query, per_source_limit, days, ts_now)
        return SourceBatch(src, src, "skipped", [], 0, "unknown source")

    with concurrent.futures.ThreadPoolExecutor(max_workers=min(max(1, len(sources)), 9)) as pool:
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


def _emit_inspect(data: object, as_json: bool, formatter) -> int:
    if as_json:
        print(json.dumps(data, indent=2, ensure_ascii=False))
    else:
        formatter(data)
    return 0


def _inspect_cites(args: argparse.Namespace) -> int:
    params: dict[str, str] = {
        "per-page": str(args.limit),
        "select": "id,title,publication_date,cited_by_count,doi,primary_location",
    }
    if args.cited_by:
        target = args.cited_by.strip()
        if not target.startswith(("https://openalex.org/", "W")):
            lookup = _openalex_params({"search": target, "per-page": "1", "select": "id,title"})
            res = json.loads(http_get(f"https://api.openalex.org/works?{urllib.parse.urlencode(lookup)}", timeout=20.0))
            results = res.get("results") or []
            if not results:
                raise RuntimeError(f"No OpenAlex work matched {target!r}")
            target = str(results[0]["id"])
        work_id = target.rsplit("/", 1)[-1]
        params["filter"] = f"cites:{work_id}"
        params["sort"] = "publication_date:desc"
    elif args.query:
        params["search"] = args.query
        params["sort"] = args.sort
    else:
        raise ValueError("inspect cites requires a query or --cited-by <work_id_or_doi_or_title>")

    url = f"https://api.openalex.org/works?{urllib.parse.urlencode(_openalex_params(params))}"
    data = json.loads(http_get(url, timeout=20.0))
    items = []
    for w in data.get("results") or []:
        loc = w.get("primary_location") or {}
        raw_url = str(loc.get("landing_page_url") or w.get("doi") or w.get("id") or "")
        canon_url, _ = canonicalize_url(raw_url)
        items.append(
            {
                "id": w.get("id", ""),
                "date": w.get("publication_date", ""),
                "cited_by": w.get("cited_by_count", 0),
                "title": _WS_RE.sub(" ", str(w.get("title") or "")).strip(),
                "url": canon_url or raw_url,
            }
        )

    def _fmt(rows: list[dict]) -> None:
        if not rows:
            print("No OpenAlex works matched.")
            return
        for r in rows:
            print(f"[{r['date']} | cites={r['cited_by']}] {r['title']}")
            print(f"  {r['url']} ({r['id']})")

    return _emit_inspect(items, args.json, _fmt)


def _inspect_arxiv(args: argparse.Namespace) -> int:
    aid = args.arxiv_id.strip()
    if aid.startswith(("http://", "https://")):
        parts = urllib.parse.urlsplit(aid)
        if m := _ARXIV_PATH_RE.match(parts.path):
            aid = m.group(1)
    url = f"https://arxiv.org/html/{urllib.parse.quote(aid)}"
    raw = http_get_text(url, timeout=20.0, accept="text/html")
    lines = _strip_html(raw).splitlines()
    if args.grep:
        pat = re.compile(args.grep, re.IGNORECASE)
        matched: list[str] = []
        for idx, ln in enumerate(lines):
            if pat.search(ln):
                lo = max(0, idx - 1)
                hi = min(len(lines), idx + 3)
                matched.append("\n".join(lines[lo:hi]))
                if len(matched) >= args.limit:
                    break
        out_text = "\n---\n".join(matched)
    else:
        out_text = "\n".join(lines[: args.max_lines])

    if args.json:
        print(json.dumps({"id": aid, "url": url, "line_count": len(lines), "text": out_text}, indent=2))
    else:
        print(out_text)
    return 0


def _inspect_hf(args: argparse.Namespace) -> int:
    if args.daily_papers:
        data = json.loads(http_get("https://huggingface.co/api/daily_papers", timeout=20.0))
        items = []
        for entry in (data or [])[: args.limit]:
            paper = entry.get("paper") or {}
            pid = str(paper.get("id") or "").strip()
            items.append(
                {
                    "id": pid,
                    "title": _WS_RE.sub(" ", str(paper.get("title") or entry.get("title") or "")).strip(),
                    "upvotes": paper.get("upvotes", 0),
                    "publishedAt": entry.get("publishedAt", ""),
                    "url": f"https://huggingface.co/papers/{pid}",
                    "arxiv_url": f"https://arxiv.org/abs/{pid}" if pid else "",
                    "summary": _WS_RE.sub(" ", str(paper.get("summary") or "")).strip()[:240],
                }
            )

        def _fmt_papers(rows: list[dict]) -> None:
            for r in rows:
                print(f"[{r['id']} | {r['upvotes']} upvotes] {r['title']}")
                print(f"  {r['url']}")
                if r["summary"]:
                    print(f"  {r['summary']}")

        return _emit_inspect(items, args.json, _fmt_papers)

    if not args.repo:
        raise ValueError("inspect hf requires <owner/repo> or --daily-papers")
    repo = args.repo.strip("/")
    if args.discussions:
        data = json.loads(http_get(f"https://huggingface.co/api/models/{repo}/discussions", timeout=20.0))
        discs = (data.get("discussions") or [])[: args.limit]
        items = [
            {
                "num": d.get("num"),
                "title": d.get("title", ""),
                "status": d.get("status", ""),
                "author": (d.get("author") or {}).get("name", ""),
                "createdAt": d.get("createdAt", ""),
                "url": f"https://huggingface.co/{repo}/discussions/{d.get('num')}",
            }
            for d in discs
        ]

        def _fmt_disc(rows: list[dict]) -> None:
            for r in rows:
                print(f"[#{r['num']} {r['status']}] {r['title']} (by {r['author']}, {r['createdAt']})")
                print(f"  {r['url']}")

        return _emit_inspect(items, args.json, _fmt_disc)

    text = http_get_text(f"https://huggingface.co/{repo}/raw/main/README.md", timeout=20.0, accept="text/plain")
    lines = text.splitlines()
    sliced = lines[: args.max_lines]
    if args.json:
        print(json.dumps({"repo": repo, "total_lines": len(lines), "text": "\n".join(sliced)}, indent=2))
    else:
        print("\n".join(sliced))
        if len(lines) > args.max_lines:
            print(f"\n... truncated ({len(lines) - args.max_lines} more lines)")
    return 0


def _inspect_reddit(args: argparse.Namespace) -> int:
    pid = args.post_id.strip()
    if "reddit.com" in pid:
        if m := re.search(r"/comments/([a-z0-9]+)", pid, re.IGNORECASE):
            pid = m.group(1)
    pid = pid.removeprefix("t3_")
    qs = urllib.parse.urlencode(
        {
            "link_id": f"t3_{pid}",
            "limit": str(min(max(args.limit, 1), 100)),
            "sort": "desc",
        }
    )
    data = json.loads(http_get(f"https://arctic-shift.photon-reddit.com/api/comments/search?{qs}", timeout=20.0))
    if isinstance(data, dict) and data.get("error") and not data.get("data"):
        raise RuntimeError(f"Arctic Shift error: {data['error']}")
    rows = data.get("data") or []
    rows.sort(key=lambda c: int(c.get("score") or 0), reverse=True)
    out = {
        "post_id": pid,
        "comments": [
            {
                "author": c.get("author", ""),
                "score": c.get("score", 0),
                "body": (c.get("body") or "").strip()[:900],
            }
            for c in rows
            if (c.get("body") or "").strip() not in ("", "[deleted]", "[removed]")
        ][: args.limit],
    }

    def _fmt(d: dict) -> None:
        print(f"Comments for post {d['post_id']} (top by score):")
        if not d["comments"]:
            print("  (no comments returned)")
            return
        for c in d["comments"]:
            print(f"\n--- u/{c['author']} (score={c['score']}) ---")
            print(c["body"])

    return _emit_inspect(out, args.json, _fmt)


def _inspect_gh_prs(args: argparse.Namespace) -> int:
    repos = _split_csv_flags(args.repo)
    gh = shutil.which("gh")

    if args.pr:
        pr_spec = args.pr.strip()
        if m := re.search(r"github\.com/([^/]+/[^/]+)/pull/([0-9]+)", pr_spec):
            repo_slug, pr_num = m.group(1), m.group(2)
        elif "#" in pr_spec and "/" in pr_spec.split("#", 1)[0]:
            repo_slug, pr_num = pr_spec.split("#", 1)
        else:
            raise ValueError("--pr expects <owner/repo#number> or a GitHub pull URL")

        row: dict | None = None
        if gh:
            proc = subprocess.run(
                [gh, "api", f"repos/{repo_slug}/pulls/{pr_num}"],
                capture_output=True,
                text=True,
                timeout=15,
                check=False,
            )
            if proc.returncode == 0 and proc.stdout.strip():
                row = json.loads(proc.stdout)
        if row is None:
            row = json.loads(
                http_get(
                    f"https://api.github.com/repos/{repo_slug}/pulls/{pr_num}",
                    timeout=15.0,
                    accept="application/vnd.github+json",
                )
            )
        out = {
            "repo": repo_slug,
            "number": row.get("number", pr_num),
            "title": row.get("title", ""),
            "state": row.get("state", ""),
            "merged": bool(row.get("merged")),
            "author": _extract_author_login(row),
            "comments": row.get("comments", 0),
            "updatedAt": row.get("updated_at", ""),
            "head": ((row.get("head") or {}).get("label") or ""),
            "base": ((row.get("base") or {}).get("label") or ""),
            "url": row.get("html_url") or f"https://github.com/{repo_slug}/pull/{pr_num}",
            "body": (row.get("body") or "").strip()[:1600],
        }

        def _fmt_one(d: dict) -> None:
            status = "merged" if d["merged"] else d["state"]
            print(f"[{d['repo']}#{d['number']} {status}] {d['title']} (@{d['author']}, {d['comments']} cmts)")
            print(f"  {d['url']} ({d['head']} -> {d['base']})")
            if d["body"]:
                print("\n" + d["body"])

        return _emit_inspect(out, args.json, _fmt_one)

    if args.code:
        if not args.query.strip():
            raise ValueError("inspect gh-prs --code requires a query")
        if not gh:
            raise RuntimeError("GitHub code search requires authenticated gh CLI")
        cmd = [gh, "search", "code", "--limit", str(args.limit), "--json", "path,repository,sha,url"]
        for r in repos[:6]:
            cmd.extend(["--repo", r])
        cmd.extend(["--", args.query.strip()])
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=15, check=False)
        if proc.returncode != 0:
            raise RuntimeError((proc.stderr or proc.stdout or f"gh exit {proc.returncode}").strip())
        raw_rows = json.loads(proc.stdout or "[]")
        items = [
            {
                "repo": _extract_repo_name(row),
                "path": row.get("path", ""),
                "sha": str(row.get("sha") or "")[:8],
                "url": row.get("url", ""),
            }
            for row in raw_rows
        ]

        def _fmt_code(rows: list[dict]) -> None:
            for r in rows:
                print(f"[{r['repo']} @ {r['sha']}] {r['path']}")
                print(f"  {r['url']}")

        return _emit_inspect(items, args.json, _fmt_code)

    q_clean = args.query.strip()
    if not q_clean and not repos:
        raise ValueError("inspect gh-prs requires a query, --repo, or --pr")

    raw_prs: list[dict] = []
    gh_ok = False
    err_detail = ""
    if gh:
        cmd = [
            gh,
            "search",
            "prs",
            "--sort",
            "comments",
            "--limit",
            str(args.limit),
            "--json",
            "repository,number,title,state,url,updatedAt,commentsCount,author,body",
        ]
        for r in repos[:6]:
            cmd.extend(["--repo", r])
        if q_clean:
            cmd.extend(["--", q_clean])
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=15, check=False)
        if proc.returncode == 0 and proc.stdout.strip():
            raw_prs = json.loads(proc.stdout)
            gh_ok = True
        else:
            err_detail = (proc.stderr or f"gh exit {proc.returncode}").strip().splitlines()[-1]

    if not gh_ok:
        q_parts = [q_clean] if q_clean else []
        q_parts.append("type:pr")
        q_parts.extend(f"repo:{r}" for r in repos[:6])
        qs = urllib.parse.urlencode({"q": " ".join(q_parts), "sort": "comments", "order": "desc", "per_page": str(args.limit)})
        try:
            payload = json.loads(http_get(f"https://api.github.com/search/issues?{qs}", timeout=15.0, accept="application/vnd.github+json"))
            raw_prs = payload.get("items") or []
        except urllib.error.HTTPError:
            if err_detail:
                raise RuntimeError(err_detail)
            raise

    items = []
    for row in raw_prs:
        author = _extract_author_login(row)
        if _is_bot_author(row, author):
            continue
        items.append(
            {
                "repo": _extract_repo_name(row),
                "number": row.get("number"),
                "state": str(row.get("state") or "").lower(),
                "title": _WS_RE.sub(" ", str(row.get("title") or "")).strip(),
                "author": author,
                "commentsCount": row.get("commentsCount") if row.get("commentsCount") is not None else row.get("comments", 0),
                "updatedAt": row.get("updatedAt") or row.get("updated_at") or "",
                "url": row.get("url") or row.get("html_url") or "",
                "body": _WS_RE.sub(" ", str(row.get("body") or "")).strip()[:300],
            }
        )

    def _fmt_prs(rows: list[dict]) -> None:
        if not rows:
            print("No pull requests matched.")
            return
        for r in rows:
            print(f"[{r['repo']}#{r['number']} {r['state']} | {r['commentsCount']} cmts] {r['title']} (@{r['author']})")
            print(f"  {r['url']}")
            if r["body"]:
                print(f"  {r['body'][:180]}")

    return _emit_inspect(items, args.json, _fmt_prs)


def _inspect_rss(args: argparse.Namespace) -> int:
    xml_text = http_get_text(
        args.url,
        timeout=20.0,
        accept="application/rss+xml, application/atom+xml, application/xml, text/xml",
    )
    entries = _parse_rss_or_atom(xml_text)
    q = (args.query or "").lower()
    items = [
        {
            "published": e["published"],
            "title": e["title"],
            "url": e["url"],
            "snippet": e["snippet"],
        }
        for e in entries
        if not q or q in f"{e['title']} {e['snippet']}".lower()
    ][: args.limit]

    def _fmt(rows: list[dict]) -> None:
        if not rows:
            print("No RSS/Atom entries matched.")
            return
        for r in rows:
            print(f"[{r['published']}] {r['title']}")
            print(f"  {r['url']}")
            if r["snippet"]:
                print(f"  {r['snippet']}")

    return _emit_inspect(items, args.json, _fmt)


def _run_inspect_cli(argv: list[str]) -> int:
    p = argparse.ArgumentParser(
        prog="social_pulse inspect",
        description="Layer 2 primary-artifact inspector (OpenAlex, arXiv HTML, HF, Reddit comments, GitHub PRs/code, RSS).",
    )
    sub = p.add_subparsers(dest="cmd", required=True)

    pc = sub.add_parser("cites", help="Search OpenAlex works or find forward citations")
    pc.add_argument("query", nargs="?", default="")
    pc.add_argument("--cited-by", default="", help="OpenAlex work ID, URL, DOI, or title")
    pc.add_argument("--sort", default="relevance_score:desc")
    pc.add_argument("-n", "--limit", type=int, default=10)
    pc.add_argument("--json", action="store_true")
    pc.set_defaults(func=_inspect_cites)

    pa = sub.add_parser("arxiv", help="Fetch arxiv.org/html full text with optional grep")
    pa.add_argument("arxiv_id", help="arXiv ID (e.g. 2401.00001) or URL")
    pa.add_argument("--grep", default="", help="Case-insensitive regex filter")
    pa.add_argument("--max-lines", type=int, default=120)
    pa.add_argument("-n", "--limit", type=int, default=10)
    pa.add_argument("--json", action="store_true")
    pa.set_defaults(func=_inspect_arxiv)

    ph = sub.add_parser("hf", help="Fetch HuggingFace daily papers, discussions, or README")
    ph.add_argument("repo", nargs="?", default="", help="HuggingFace repo id (owner/name)")
    ph.add_argument("--daily-papers", action="store_true")
    ph.add_argument("--discussions", action="store_true")
    ph.add_argument("--readme", action="store_true")
    ph.add_argument("--max-lines", type=int, default=120)
    ph.add_argument("-n", "--limit", type=int, default=10)
    ph.add_argument("--json", action="store_true")
    ph.set_defaults(func=_inspect_hf)

    pr = sub.add_parser("reddit", help="Fetch Reddit thread comments via Arctic Shift")
    pr.add_argument("post_id", help="Reddit post ID or URL")
    pr.add_argument("-n", "--limit", type=int, default=15)
    pr.add_argument("--json", action="store_true")
    pr.set_defaults(func=_inspect_reddit)

    pg = sub.add_parser("gh-prs", help="Search unmerged GitHub PRs, inspect PR body, or search code")
    pg.add_argument("query", nargs="?", default="")
    pg.add_argument("--repo", action="append", default=[], help="Filter by owner/repo")
    pg.add_argument("--pr", default="", help="Fetch single PR details (owner/repo#num or URL)")
    pg.add_argument("--code", action="store_true", help="Search repository code via gh")
    pg.add_argument("-n", "--limit", type=int, default=10)
    pg.add_argument("--json", action="store_true")
    pg.set_defaults(func=_inspect_gh_prs)

    pf = sub.add_parser("rss", help="Fetch and optionally filter any RSS 2.0 or Atom feed")
    pf.add_argument("url")
    pf.add_argument("--query", default="", help="Case-insensitive substring filter")
    pf.add_argument("-n", "--limit", type=int, default=10)
    pf.add_argument("--json", action="store_true")
    pf.set_defaults(func=_inspect_rss)

    args = p.parse_args(argv)
    try:
        return args.func(args)
    except urllib.error.HTTPError as exc:
        hint = " (hint: set OPENALEX_API_KEY)" if exc.code == 429 and "openalex.org" in str(exc.url) else ""
        print(f"HTTP {exc.code}: {exc.reason} ({exc.url}){hint}", file=sys.stderr)
        return 2
    except (urllib.error.URLError, TimeoutError, OSError, ET.ParseError, RuntimeError, ValueError, json.JSONDecodeError) as exc:
        print(f"Inspect error: {exc}", file=sys.stderr)
        return 2


def main(argv: list[str] | None = None) -> int:
    argv_list = list(sys.argv[1:] if argv is None else argv)
    if argv_list and argv_list[0] == "inspect":
        return _run_inspect_cli(argv_list[1:])

    parser = argparse.ArgumentParser(
        prog="social_pulse",
        description="Parallel multi-source social & technical signal triangulation.",
    )
    parser.add_argument("--query", default="", help="Search query or knitter boolean expression")
    parser.add_argument(
        "--sources",
        default="auto",
        help="Comma-separated sources, 'auto' (default 7 + github_prs/rss when set), or 'all'",
    )
    parser.add_argument("--knitter-handles", action="append", default=[], help="X handle(s) for knitter -u")
    parser.add_argument("--pull-images", type=pathlib.Path, help="Pass --images <dir> to knitter")
    parser.add_argument("--subreddits", action="append", default=[], help="Comma-separated subreddits")
    parser.add_argument("--repo", action="append", default=[], help="Repository filter (owner/repo) for github_prs")
    parser.add_argument("--rss", action="append", default=[], help="RSS/Atom feed URL(s)")
    parser.add_argument("--days", type=int, default=14, help="Lookback window in days (default: 14)")
    parser.add_argument("--limit", type=int, default=20, help="Max ranked clusters (default: 20)")
    parser.add_argument("--format", choices=("md", "json"), default="md", help="Output format")
    args = parser.parse_args(argv_list)

    handles = _split_csv_flags(args.knitter_handles)
    subreddits = _split_csv_flags(args.subreddits)
    repos = _split_csv_flags(args.repo)
    rss_urls = _split_csv_flags(args.rss)
    if not args.query.strip() and not handles and not repos and not rss_urls:
        parser.error("provide --query, --knitter-handles, --repo, or --rss")
    if args.days < 1 or args.limit < 1:
        parser.error("--days and --limit must be >= 1")

    src_mode = args.sources.strip().lower()
    if src_mode == "auto":
        sources = list(DEFAULT_SOURCES)
        if repos and "github_prs" not in sources:
            sources.append("github_prs")
        if rss_urls and "rss" not in sources:
            sources.append("rss")
    elif src_mode == "all":
        sources = [s for s in ALL_SOURCES if s != "rss" or rss_urls]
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
        repos=repos,
        rss_urls=rss_urls,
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
