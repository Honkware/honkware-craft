// Multi-threaded zero-crate polyglot repository graph engine, Drain log filter, and session profiler.
// Compiles offline with standard `rustc -C opt-level=3 --edition 2021`.

use std::collections::{HashMap, HashSet};
use std::env;
use std::fmt::Write as _;
use std::fs;
use std::io::{BufRead, BufReader, Read, Write};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::thread;

const SKIP_DIRS: &[&str] = &[
    ".git", ".hg", ".svn", "node_modules", "dist", "build", "target", ".next",
    ".nuxt", ".svelte-kit", ".astro", ".wrangler", "coverage", "vendor",
    "__pycache__", ".venv", "venv", ".pytest_cache", ".mypy_cache", ".ruff_cache",
    ".cache", ".tox", ".eggs", "out",
];

const SKIP_FILES: &[&str] = &[
    "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb",
    "Cargo.lock", "poetry.lock", "uv.lock", "go.sum", "composer.lock", "Podfile.lock",
];

const NOISE_SYMBOLS: &[&str] = &[
    "main", "new", "default", "from", "into", "clone", "fmt", "drop", "deref",
    "init", "setup", "teardown", "run", "get", "set", "len", "is_empty",
    "test", "tests", "err", "error", "result", "value", "item", "data",
    "index", "config", "options", "props", "state", "render", "build", "self",
];

const CONTROL_KEYWORDS: &[&str] = &[
    "if", "else", "for", "while", "loop", "switch", "match", "catch",
    "return", "sizeof", "alignof", "typeof", "delete", "throw", "super",
];

#[derive(Clone, Copy, PartialEq, Eq)]
enum Lang {
    Rust,
    Python,
    TsJs,
    Go,
    Cpp,
    Jvm,
    Mojo,
    Shell,
}

impl Lang {
    fn from_path(path: &Path) -> Option<Self> {
        let ext = path.extension()?.to_str()?;
        match ext.to_ascii_lowercase().as_str() {
            "rs" => Some(Self::Rust),
            "py" => Some(Self::Python),
            "ts" | "tsx" | "js" | "jsx" | "mjs" | "cjs" | "svelte" | "vue" => Some(Self::TsJs),
            "go" => Some(Self::Go),
            "c" | "h" | "cc" | "cpp" | "hpp" => Some(Self::Cpp),
            "java" | "kt" => Some(Self::Jvm),
            "mojo" => Some(Self::Mojo),
            "sh" => Some(Self::Shell),
            _ => None,
        }
    }
}

#[derive(Clone)]
struct SymbolSpan {
    name: String,
    kind: &'static str,
    sig: String,
    parent: String,
    start: u32,
    end: u32,
}

struct FileNode {
    idx: u32,
    rel: String,
    path: PathBuf,
    lang: Lang,
    line_count: u32,
    is_test: bool,
    is_dirty: bool,
    symbols: Vec<SymbolSpan>,
    imports: Vec<String>,
    ident_counts: HashMap<String, u32>,
}

struct CsrGraph {
    n: usize,
    row_offsets: Vec<u32>,
    col_indices: Vec<u32>,
    weights: Vec<f64>,
    out_sums: Vec<f64>,
}

fn is_ident_start(b: u8) -> bool {
    b.is_ascii_alphabetic() || b == b'_' || b == b'$'
}

fn is_ident_continue(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_' || b == b'$'
}

fn should_skip_rel(rel: &str) -> bool {
    let file_name = rel.rsplit('/').next().unwrap_or(rel);
    if SKIP_FILES.contains(&file_name) {
        return true;
    }
    let low = file_name.to_ascii_lowercase();
    if low.ends_with(".min.js")
        || low.ends_with(".min.css")
        || low.ends_with(".map")
        || low.ends_with(".lock")
    {
        return true;
    }
    for seg in rel.split('/') {
        if SKIP_DIRS.contains(&seg) {
            return true;
        }
    }
    false
}

fn is_test_rel(rel: &str) -> bool {
    let low = format!("/{}", rel.to_ascii_lowercase());
    low.contains(".test.")
        || low.contains(".spec.")
        || low.contains("_test.")
        || low.contains("/test_")
        || low.contains("/tests/")
        || low.contains("/test/")
        || low.contains("/__tests__/")
        || low.contains("/benches/")
}

fn split_identifier(ident: &str) -> Vec<String> {
    let mut out: Vec<String> = Vec::new();
    let bytes = ident.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        while i < bytes.len() && !bytes[i].is_ascii_alphanumeric() {
            i += 1;
        }
        if i >= bytes.len() {
            break;
        }
        let start = i;
        if bytes[i].is_ascii_digit() {
            while i < bytes.len() && bytes[i].is_ascii_digit() {
                i += 1;
            }
        } else if bytes[i].is_ascii_uppercase() {
            while i < bytes.len() && bytes[i].is_ascii_uppercase() {
                if i > start && i + 1 < bytes.len() && bytes[i + 1].is_ascii_lowercase() {
                    break;
                }
                i += 1;
            }
            if i == start + 1 {
                while i < bytes.len() && bytes[i].is_ascii_lowercase() {
                    i += 1;
                }
            }
        } else {
            while i < bytes.len() && bytes[i].is_ascii_lowercase() {
                i += 1;
            }
        }
        if i > start {
            let tok = ident[start..i].to_ascii_lowercase();
            if !out.contains(&tok) {
                out.push(tok);
            }
        }
    }
    let full = ident.to_ascii_lowercase();
    if full.len() >= 3 && !out.contains(&full) {
        out.push(full);
    }
    out
}

fn mask_source_bytes(src: &[u8], lang: Lang) -> Vec<u8> {
    let n = src.len();
    let mut out = vec![b' '; n];
    let use_hash = matches!(lang, Lang::Python | Lang::Mojo | Lang::Shell);
    let use_slash = !use_hash;
    let mut i = 0;

    while i < n {
        let b = src[i];
        if b == b'\n' {
            out[i] = b'\n';
            i += 1;
            continue;
        }

        if use_hash && i + 2 < n && ((b == b'"' && src[i + 1] == b'"' && src[i + 2] == b'"') || (b == b'\'' && src[i + 1] == b'\'' && src[i + 2] == b'\'')) {
            let q = b;
            i += 3;
            while i < n {
                if src[i] == b'\n' {
                    out[i] = b'\n';
                    i += 1;
                } else if i + 2 < n && src[i] == q && src[i + 1] == q && src[i + 2] == q {
                    i += 3;
                    break;
                } else {
                    i += 1;
                }
            }
            continue;
        }

        if lang == Lang::Rust && (b == b'r' || (b == b'b' && i + 1 < n && src[i + 1] == b'r')) {
            let r_pos = if b == b'b' { i + 1 } else { i };
            let mut hashes = 0usize;
            let mut k = r_pos + 1;
            while k < n && src[k] == b'#' {
                hashes += 1;
                k += 1;
            }
            if k < n && src[k] == b'"' {
                i = k + 1;
                while i < n {
                    if src[i] == b'\n' {
                        out[i] = b'\n';
                        i += 1;
                    } else if src[i] == b'"' && i + hashes < n && src[i + 1..i + 1 + hashes].iter().all(|&c| c == b'#') {
                        i += 1 + hashes;
                        break;
                    } else {
                        i += 1;
                    }
                }
                continue;
            }
        }

        if use_slash && b == b'/' && i + 1 < n && src[i + 1] == b'/' {
            while i < n && src[i] != b'\n' {
                i += 1;
            }
            continue;
        }

        if use_slash && b == b'/' && i + 1 < n && src[i + 1] == b'*' {
            i += 2;
            while i < n {
                if src[i] == b'\n' {
                    out[i] = b'\n';
                    i += 1;
                } else if i + 1 < n && src[i] == b'*' && src[i + 1] == b'/' {
                    i += 2;
                    break;
                } else {
                    i += 1;
                }
            }
            continue;
        }

        if use_hash && b == b'#' {
            while i < n && src[i] != b'\n' {
                i += 1;
            }
            continue;
        }

        if b == b'"' || b == b'\'' || (matches!(lang, Lang::TsJs | Lang::Go) && b == b'`') {
            if lang == Lang::Rust && b == b'\'' {
                let is_char_lit = (i + 2 < n && src[i + 1] != b'\\' && src[i + 1] != b'\n' && src[i + 2] == b'\'')
                    || (i + 3 < n && src[i + 1] == b'\\' && src[i + 3] == b'\'');
                if !is_char_lit {
                    out[i] = b;
                    i += 1;
                    continue;
                }
            }
            let quote = b;
            i += 1;
            while i < n {
                let c = src[i];
                if c == b'\\' && i + 1 < n {
                    if src[i + 1] == b'\n' {
                        out[i + 1] = b'\n';
                    }
                    i += 2;
                    continue;
                }
                if c == b'\n' {
                    out[i] = b'\n';
                    i += 1;
                    if quote != b'`' {
                        break;
                    }
                    continue;
                }
                i += 1;
                if c == quote {
                    break;
                }
            }
            continue;
        }

        out[i] = b;
        i += 1;
    }
    out
}

fn find_brace_span_end(masked_lines: &[&str], start_idx: usize) -> u32 {
    let n = masked_lines.len();
    let mut pdepth = 0i32;
    let mut bdepth = 0i32;
    let mut seen_brace = false;
    let sig_limit = n.min(start_idx + 30);

    for (i, &ln) in masked_lines.iter().enumerate().skip(start_idx) {
        if !seen_brace && i >= sig_limit && pdepth == 0 {
            return (start_idx + 1) as u32;
        }
        for b in ln.bytes() {
            if !seen_brace {
                match b {
                    b'(' => pdepth += 1,
                    b')' => pdepth = (pdepth - 1).max(0),
                    b'{' if pdepth == 0 => {
                        seen_brace = true;
                        bdepth = 1;
                    }
                    b';' if pdepth == 0 => return (i + 1) as u32,
                    _ => {}
                }
            } else {
                match b {
                    b'{' => bdepth += 1,
                    b'}' => {
                        bdepth -= 1;
                        if bdepth <= 0 {
                            return (i + 1) as u32;
                        }
                    }
                    _ => {}
                }
            }
        }
    }
    if seen_brace { n as u32 } else { (start_idx + 1) as u32 }
}

fn find_indent_span_end(raw_lines: &[&str], masked_lines: &[&str], start_idx: usize, base_indent: usize) -> u32 {
    let n = raw_lines.len();
    let mut end_line = start_idx + 1;
    let mut pdepth = 0i32;
    let mut in_header = true;

    for i in start_idx..n {
        let m_trim = masked_lines[i].trim();
        if in_header {
            for b in masked_lines[i].bytes() {
                if b == b'(' || b == b'[' {
                    pdepth += 1;
                } else if b == b')' || b == b']' {
                    pdepth -= 1;
                }
            }
            if pdepth <= 0 && m_trim.ends_with(':') {
                in_header = false;
            }
            end_line = i + 1;
            continue;
        }
        let r_trim = raw_lines[i].trim();
        if r_trim.is_empty() || r_trim.starts_with('#') {
            continue;
        }
        let cur_indent = raw_lines[i]
            .bytes()
            .take_while(|&c| c == b' ' || c == b'\t')
            .map(|c| if c == b'\t' { 4 } else { 1 })
            .sum::<usize>();
        if cur_indent <= base_indent {
            break;
        }
        end_line = i + 1;
    }
    end_line as u32
}

fn attach_leading_attrs(raw_lines: &[&str], decl_idx: usize) -> u32 {
    let mut idx = decl_idx;
    let mut bracket_balance = 0i32;
    while idx > 0 {
        let prev = raw_lines[idx - 1].trim();
        if prev.is_empty() {
            break;
        }
        if (prev.ends_with(']') && prev.contains("#[")) || bracket_balance > 0 {
            let opens = prev.bytes().filter(|&b| b == b'[').count() as i32;
            let closes = prev.bytes().filter(|&b| b == b']').count() as i32;
            bracket_balance += closes - opens;
            idx -= 1;
            if bracket_balance <= 0 {
                bracket_balance = 0;
            }
            continue;
        }
        if prev.starts_with("#[") || prev.starts_with('@') {
            idx -= 1;
            continue;
        }
        break;
    }
    (idx + 1) as u32
}

fn compact_signature(raw_lines: &[&str], start_idx: usize) -> String {
    let mut merged = String::new();
    let end_i = raw_lines.len().min(start_idx + 6);
    for &ln in &raw_lines[start_idx..end_i] {
        let t = ln.trim();
        if t.is_empty() {
            break;
        }
        if !merged.is_empty() {
            merged.push(' ');
        }
        merged.push_str(t);
        if t.contains('{') || t.contains(';') || merged.ends_with(':') {
            break;
        }
    }
    let collapsed: String = merged.split_whitespace().collect::<Vec<_>>().join(" ");
    let before_brace = collapsed.split('{').next().unwrap_or(&collapsed).trim_end_matches(';').trim();
    let cleaned = if let Some(eq_idx) = before_brace.find('=') {
        let bytes = before_brace.as_bytes();
        let next_b = bytes.get(eq_idx + 1).copied().unwrap_or(0);
        let prev_b = if eq_idx > 0 { bytes[eq_idx - 1] } else { 0 };
        if next_b != b'>' && next_b != b'=' && prev_b != b'!' && prev_b != b'<' && prev_b != b'>' {
            before_brace[..eq_idx].trim()
        } else {
            before_brace
        }
    } else {
        before_brace
    };
    if cleaned.chars().count() > 84 {
        cleaned.chars().take(84).collect()
    } else {
        cleaned.to_string()
    }
}

fn parse_line_tokens(line: &str) -> Vec<&str> {
    let mut out = Vec::new();
    let bytes = line.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        if is_ident_start(bytes[i]) {
            let s = i;
            i += 1;
            while i < bytes.len() && is_ident_continue(bytes[i]) {
                i += 1;
            }
            out.push(&line[s..i]);
        } else {
            i += 1;
        }
    }
    out
}

fn parse_file_node(idx: u32, rel: String, path: PathBuf, lang: Lang, is_dirty: bool) -> Option<FileNode> {
    let meta = fs::metadata(&path).ok()?;
    if meta.len() > 600_000 {
        return None;
    }
    let raw_bytes = fs::read(&path).ok()?;
    let text = String::from_utf8_lossy(&raw_bytes);
    let masked_bytes = mask_source_bytes(text.as_bytes(), lang);
    let masked = String::from_utf8_lossy(&masked_bytes);

    let raw_lines: Vec<&str> = text.lines().collect();
    let masked_lines: Vec<&str> = masked.lines().collect();
    let line_count = raw_lines.len() as u32;

    let mut ident_cutoff = masked.len();
    if lang == Lang::Rust {
        for (li, &ml) in masked_lines.iter().enumerate() {
            if ml.contains("cfg") && ml.contains("test") {
                let compact: String = ml.chars().filter(|c| !c.is_whitespace()).collect();
                if compact.starts_with("#[cfg(test)]") {
                    ident_cutoff = masked_lines[..li].iter().map(|s| s.len() + 1).sum::<usize>().min(masked.len());
                    break;
                }
            }
        }
    }

    let mut ident_counts: HashMap<String, u32> = HashMap::new();
    let id_slice = masked.as_bytes();
    let id_end = ident_cutoff.min(id_slice.len());
    let mut pos = 0;
    while pos < id_end {
        if is_ident_start(id_slice[pos]) {
            let s = pos;
            pos += 1;
            while pos < id_end && is_ident_continue(id_slice[pos]) {
                pos += 1;
            }
            if pos - s >= 3 {
                if let Ok(tok) = std::str::from_utf8(&id_slice[s..pos]) {
                    if let Some(cnt) = ident_counts.get_mut(tok) {
                        *cnt += 1;
                    } else {
                        ident_counts.insert(tok.to_string(), 1);
                    }
                }
            }
        } else {
            pos += 1;
        }
    }

    let mut symbols: Vec<SymbolSpan> = Vec::new();
    let mut imports: Vec<String> = Vec::new();
    let mut active_parent = String::new();
    let mut parent_end = 0u32;
    let mut parent_indent = 0usize;
    let mut go_import_block = false;

    for (li, &mline) in masked_lines.iter().enumerate() {
        let lineno = (li + 1) as u32;
        let raw_ln = raw_lines.get(li).copied().unwrap_or("");
        let indent = mline
            .bytes()
            .take_while(|&c| c == b' ' || c == b'\t')
            .map(|c| if c == b'\t' { 4 } else { 1 })
            .sum::<usize>();
        let trimmed = mline.trim();
        if trimmed.is_empty() {
            continue;
        }

        if matches!(lang, Lang::Python | Lang::Mojo) {
            if !active_parent.is_empty() && indent <= parent_indent && !raw_ln.trim_start().starts_with('@') {
                active_parent.clear();
            }
        } else if lineno > parent_end {
            active_parent.clear();
        }

        match lang {
            Lang::Rust => {
                let raw_trim = raw_ln.trim();
                if raw_trim.starts_with("use ") || raw_trim.starts_with("pub use ") {
                    let mut stmt = raw_trim.trim_start_matches("pub ").trim_start_matches("use ").to_string();
                    let mut k = li + 1;
                    while !stmt.contains(';') && k < raw_lines.len().min(li + 8) {
                        stmt.push_str(raw_lines[k].trim());
                        k += 1;
                    }
                    let clean: String = stmt.split(';').next().unwrap_or("").chars().filter(|c| !c.is_whitespace()).collect();
                    if !clean.is_empty() {
                        imports.push(clean);
                    }
                }
                if indent > 0 && active_parent.is_empty() {
                    continue;
                }
                let tb = trimmed.as_bytes();
                if !is_ident_start(tb[0]) {
                    continue;
                }
                let mut w_end = 1usize;
                while w_end < tb.len() && is_ident_continue(tb[w_end]) {
                    w_end += 1;
                }
                let head_word = &trimmed[..w_end];
                if !matches!(
                    head_word,
                    "pub" | "crate" | "super" | "in" | "self" | "default" | "const"
                        | "async" | "unsafe" | "extern" | "fn" | "struct" | "enum"
                        | "trait" | "type" | "mod" | "static" | "union" | "impl" | "macro_rules"
                ) {
                    continue;
                }
                let toks = parse_line_tokens(trimmed);
                if toks.is_empty() {
                    continue;
                }
                if indent == 0 && (toks[0] == "impl" || (toks.len() > 1 && toks[0] == "unsafe" && toks[1] == "impl")) {
                    let end = find_brace_span_end(&masked_lines, li);
                    let mut header = trimmed.to_string();
                    let mut h_idx = li + 1;
                    while !header.contains('{') && !header.contains(';') && h_idx < masked_lines.len().min(li + 4) {
                        header.push(' ');
                        header.push_str(masked_lines[h_idx].trim());
                        h_idx += 1;
                    }
                    let mut rest = header.trim_start();
                    if let Some(after) = rest.strip_prefix("unsafe") {
                        rest = after.trim_start();
                    }
                    if let Some(after) = rest.strip_prefix("impl") {
                        rest = after.trim_start();
                    }
                    if rest.starts_with('<') {
                        let rb = rest.as_bytes();
                        let mut depth = 0i32;
                        let mut k = 0;
                        while k < rb.len() {
                            if rb[k] == b'<' {
                                depth += 1;
                            } else if rb[k] == b'>' && !(k > 0 && matches!(rb[k - 1], b'-' | b'=')) {
                                depth -= 1;
                                if depth == 0 {
                                    rest = rest[k + 1..].trim_start();
                                    break;
                                }
                            }
                            k += 1;
                        }
                    }
                    let rb = rest.as_bytes();
                    let mut ang = 0i32;
                    let mut par = 0i32;
                    let mut brk = 0i32;
                    let mut stop_at = rb.len();
                    let mut for_rhs: Option<usize> = None;
                    let mut k = 0;
                    while k < rb.len() {
                        match rb[k] {
                            b'<' => ang += 1,
                            b'>' if ang > 0 && !(k > 0 && matches!(rb[k - 1], b'-' | b'=')) => ang -= 1,
                            b'(' => par += 1,
                            b')' if par > 0 => par -= 1,
                            b'[' => brk += 1,
                            b']' if brk > 0 => brk -= 1,
                            b'{' | b';' if ang == 0 && par == 0 && brk == 0 => {
                                stop_at = k;
                                break;
                            }
                            _ if ang == 0 && par == 0 && brk == 0 => {
                                if rest[k..].starts_with("where")
                                    && (k == 0 || !is_ident_continue(rb[k - 1]))
                                    && rest.get(k + 5..k + 6).map(|s| !is_ident_continue(s.as_bytes()[0])).unwrap_or(true)
                                {
                                    stop_at = k;
                                    break;
                                }
                                if rest[k..].starts_with("for")
                                    && (k == 0 || !is_ident_continue(rb[k - 1]))
                                    && rest.get(k + 3..k + 4).map(|s| !is_ident_continue(s.as_bytes()[0])).unwrap_or(true)
                                {
                                    for_rhs = Some(k + 3);
                                }
                            }
                            _ => {}
                        }
                        k += 1;
                    }
                    let target_slice = if let Some(rhs) = for_rhs {
                        rest[rhs..stop_at].trim()
                    } else {
                        rest[..stop_at].trim()
                    };
                    let head_no_gen = target_slice.split('<').next().unwrap_or(target_slice).trim();
                    let target_toks = parse_line_tokens(head_no_gen);
                    let target = target_toks
                        .iter()
                        .rev()
                        .find(|&&t| !matches!(t, "mut" | "dyn" | "const" | "pub"))
                        .copied()
                        .unwrap_or("");
                    if !target.is_empty() {
                        active_parent = target.to_string();
                        parent_end = end;
                    }
                    continue;
                }
                if trimmed.starts_with("macro_rules!") && toks.len() >= 2 && indent == 0 {
                    let start = attach_leading_attrs(&raw_lines, li);
                    let end = find_brace_span_end(&masked_lines, li);
                    symbols.push(SymbolSpan {
                        name: toks[1].to_string(),
                        kind: "macro",
                        sig: compact_signature(&raw_lines, li),
                        parent: String::new(),
                        start,
                        end,
                    });
                    continue;
                }
                let mut kw_pos = None;
                for (ti, &t) in toks.iter().enumerate() {
                    if matches!(t, "fn" | "struct" | "enum" | "trait" | "type" | "mod" | "const" | "static" | "union") {
                        if t == "const" && toks.get(ti + 1).copied() == Some("fn") {
                            continue;
                        }
                        if t == "const" && toks.get(ti + 1).copied() == Some("unsafe") {
                            continue;
                        }
                        kw_pos = Some((ti, t));
                        break;
                    }
                }
                if let Some((ti, kw)) = kw_pos {
                    let allowed_prefix = toks[..ti]
                        .iter()
                        .all(|&p| matches!(p, "pub" | "crate" | "super" | "in" | "self" | "default" | "const" | "async" | "unsafe" | "extern"));
                    if allowed_prefix {
                        if let Some(&sym_name) = toks.get(ti + 1) {
                            if sym_name == "_" {
                                continue;
                            }
                            if kw == "mod" && trimmed.ends_with(';') {
                                imports.push(format!("mod::{sym_name}"));
                            }
                            if indent > 0 && (active_parent.is_empty() || !matches!(kw, "fn" | "type" | "const")) {
                                continue;
                            }
                            let start = attach_leading_attrs(&raw_lines, li);
                            let end = find_brace_span_end(&masked_lines, li);
                            let parent = if indent > 0 { active_parent.clone() } else { String::new() };
                            let sig = if parent.is_empty() {
                                compact_signature(&raw_lines, li)
                            } else {
                                format!("  {}", compact_signature(&raw_lines, li))
                            };
                            let kind = match kw {
                                "fn" if !parent.is_empty() => "method",
                                "fn" => "fn",
                                "struct" => "struct",
                                "enum" => "enum",
                                "trait" => "trait",
                                "type" => "type",
                                "mod" => "mod",
                                _ => "const",
                            };
                            symbols.push(SymbolSpan {
                                name: sym_name.to_string(),
                                kind,
                                sig,
                                parent,
                                start,
                                end,
                            });
                        }
                    }
                }
            }

            Lang::Python | Lang::Mojo => {
                let raw_trim = raw_ln.trim();
                if raw_trim.starts_with("import ") {
                    let rest = raw_trim.trim_start_matches("import ");
                    for part in rest.split(',') {
                        let m = part.split_whitespace().next().unwrap_or("").trim();
                        if !m.is_empty() {
                            imports.push(m.to_string());
                        }
                    }
                } else if raw_trim.starts_with("from ") {
                    if let Some((lhs, rhs)) = raw_trim.trim_start_matches("from ").split_once(" import ") {
                        let base = lhs.trim();
                        if !base.is_empty() {
                            imports.push(base.to_string());
                        }
                        for item in rhs.trim_matches(|c| c == '(' || c == ')').split(',') {
                            let sym = item.split_whitespace().next().unwrap_or("").trim();
                            if !sym.is_empty() && sym != "*" {
                                imports.push(format!("{base}.{sym}"));
                            }
                        }
                    }
                }

                let toks = parse_line_tokens(trimmed);
                if toks.is_empty() || indent > 8 {
                    continue;
                }
                let (kw, sym_opt) = if toks[0] == "async" && toks.len() >= 3 && (toks[1] == "def" || toks[1] == "fn") {
                    (toks[1], Some(toks[2]))
                } else if matches!(toks[0], "def" | "fn" | "class" | "struct" | "trait" | "type" | "alias" | "comptime") {
                    (toks[0], toks.get(1).copied())
                } else {
                    ("", None)
                };
                if let Some(sym_name) = sym_opt {
                    if indent > 0 && active_parent.is_empty() {
                        continue;
                    }
                    let start = attach_leading_attrs(&raw_lines, li);
                    let end = if matches!(kw, "type" | "alias" | "comptime") {
                        lineno
                    } else {
                        find_indent_span_end(&raw_lines, &masked_lines, li, indent)
                    };
                    let is_container = matches!(kw, "class" | "struct" | "trait");
                    let parent = if indent > 0 && !active_parent.is_empty() {
                        active_parent.clone()
                    } else {
                        String::new()
                    };
                    if is_container && indent == 0 {
                        active_parent = sym_name.to_string();
                        parent_indent = indent;
                    }
                    let sig = if parent.is_empty() {
                        compact_signature(&raw_lines, li)
                    } else {
                        format!("  {}", compact_signature(&raw_lines, li))
                    };
                    let kind = if !parent.is_empty() {
                        "method"
                    } else if is_container {
                        "class"
                    } else if matches!(kw, "type" | "alias" | "comptime") {
                        "type"
                    } else {
                        "fn"
                    };
                    symbols.push(SymbolSpan {
                        name: sym_name.to_string(),
                        kind,
                        sig,
                        parent,
                        start,
                        end,
                    });
                }
            }

            Lang::TsJs => {
                let raw_trim = raw_ln.trim();
                if (raw_trim.starts_with("import ") || raw_trim.starts_with("export ") || raw_trim.contains("require("))
                    && (raw_trim.contains('\'') || raw_trim.contains('"'))
                {
                    for quote in ['\'', '"'] {
                        if let Some(q1) = raw_trim.rfind(quote) {
                            if let Some(q0) = raw_trim[..q1].rfind(quote) {
                                let spec = &raw_trim[q0 + 1..q1];
                                if !spec.is_empty() {
                                    imports.push(spec.to_string());
                                    break;
                                }
                            }
                        }
                    }
                }

                let toks = parse_line_tokens(trimmed);
                if toks.is_empty() {
                    continue;
                }
                if indent <= 2 {
                    let mut idx_t = 0;
                    while idx_t < toks.len() && matches!(toks[idx_t], "export" | "default" | "declare" | "abstract" | "async") {
                        idx_t += 1;
                    }
                    if let Some(&kw) = toks.get(idx_t) {
                        if matches!(kw, "function" | "class" | "interface" | "type" | "enum") {
                            if let Some(&sym_name) = toks.get(idx_t + 1) {
                                let start = attach_leading_attrs(&raw_lines, li);
                                let end = find_brace_span_end(&masked_lines, li);
                                if matches!(kw, "class" | "interface") {
                                    active_parent = sym_name.to_string();
                                    parent_end = end;
                                }
                                let kind = match kw {
                                    "class" => "class",
                                    "interface" => "interface",
                                    "type" => "type",
                                    "enum" => "enum",
                                    _ => "fn",
                                };
                                symbols.push(SymbolSpan {
                                    name: sym_name.to_string(),
                                    kind,
                                    sig: compact_signature(&raw_lines, li),
                                    parent: String::new(),
                                    start,
                                    end,
                                });
                                continue;
                            }
                        } else if kw == "const" && (toks[0] == "export" || trimmed.contains("=>")) {
                            if let Some(&sym_name) = toks.get(idx_t + 1) {
                                let end = find_brace_span_end(&masked_lines, li);
                                symbols.push(SymbolSpan {
                                    name: sym_name.to_string(),
                                    kind: "fn",
                                    sig: compact_signature(&raw_lines, li),
                                    parent: String::new(),
                                    start: lineno,
                                    end,
                                });
                                continue;
                            }
                        }
                    }
                } else if !active_parent.is_empty() && indent <= 8 && trimmed.contains('(') {
                    let mut idx_t = 0;
                    while idx_t < toks.len()
                        && matches!(
                            toks[idx_t],
                            "public" | "private" | "protected" | "static" | "readonly" | "async" | "override" | "abstract" | "get" | "set"
                        )
                    {
                        idx_t += 1;
                    }
                    if let Some(&mname) = toks.get(idx_t) {
                        if !CONTROL_KEYWORDS.contains(&mname) && mname != "constructor" {
                            let start = attach_leading_attrs(&raw_lines, li);
                            let end = find_brace_span_end(&masked_lines, li);
                            symbols.push(SymbolSpan {
                                name: mname.to_string(),
                                kind: "method",
                                sig: format!("  {}", compact_signature(&raw_lines, li)),
                                parent: active_parent.clone(),
                                start,
                                end,
                            });
                        }
                    }
                }
            }

            Lang::Go => {
                let raw_trim = raw_ln.trim();
                if raw_trim.starts_with("import (") {
                    go_import_block = true;
                    continue;
                }
                if go_import_block {
                    if raw_trim.starts_with(')') {
                        go_import_block = false;
                        continue;
                    }
                    if let (Some(q0), Some(q1)) = (raw_trim.find('"'), raw_trim.rfind('"')) {
                        if q1 > q0 {
                            imports.push(raw_trim[q0 + 1..q1].to_string());
                        }
                    }
                    continue;
                }
                if raw_trim.starts_with("import ") {
                    if let (Some(q0), Some(q1)) = (raw_trim.find('"'), raw_trim.rfind('"')) {
                        if q1 > q0 {
                            imports.push(raw_trim[q0 + 1..q1].to_string());
                        }
                    }
                    continue;
                }
                if indent == 0 && trimmed.starts_with("func ") {
                    let rest = trimmed.trim_start_matches("func").trim_start();
                    let (recv_type, fn_part) = if rest.starts_with('(') {
                        if let Some(close_p) = rest.find(')') {
                            let recv_inside = &rest[1..close_p];
                            let r_toks = parse_line_tokens(recv_inside);
                            let r_ty = r_toks.last().copied().unwrap_or("");
                            (r_ty, rest[close_p + 1..].trim_start())
                        } else {
                            ("", rest)
                        }
                    } else {
                        ("", rest)
                    };
                    let f_toks = parse_line_tokens(fn_part);
                    if let Some(&fname) = f_toks.first() {
                        let end = find_brace_span_end(&masked_lines, li);
                        symbols.push(SymbolSpan {
                            name: fname.to_string(),
                            kind: if recv_type.is_empty() { "fn" } else { "method" },
                            sig: compact_signature(&raw_lines, li),
                            parent: recv_type.to_string(),
                            start: lineno,
                            end,
                        });
                    }
                } else if indent == 0 && trimmed.starts_with("type ") {
                    let toks = parse_line_tokens(trimmed);
                    if toks.len() >= 3 {
                        let end = find_brace_span_end(&masked_lines, li);
                        let kind = match toks[2] {
                            "struct" => "struct",
                            "interface" => "interface",
                            _ => "type",
                        };
                        symbols.push(SymbolSpan {
                            name: toks[1].to_string(),
                            kind,
                            sig: compact_signature(&raw_lines, li),
                            parent: String::new(),
                            start: lineno,
                            end,
                        });
                    }
                }
            }

            Lang::Cpp => {
                let raw_trim = raw_ln.trim();
                if raw_trim.starts_with("#include") {
                    if let Some(s) = raw_trim.find(['"', '<']) {
                        if let Some(e) = raw_trim[s + 1..].find(['"', '>']) {
                            imports.push(raw_trim[s + 1..s + 1 + e].to_string());
                        }
                    }
                    continue;
                }
                let toks = parse_line_tokens(trimmed);
                if toks.is_empty() || indent > 4 {
                    continue;
                }
                if let Some(pos_kw) = toks.iter().position(|&t| matches!(t, "struct" | "class" | "enum" | "namespace" | "union")) {
                    if let Some(&tname) = toks.get(pos_kw + 1) {
                        let end = find_brace_span_end(&masked_lines, li);
                        if matches!(toks[pos_kw], "struct" | "class") {
                            active_parent = tname.to_string();
                            parent_end = end;
                        }
                        symbols.push(SymbolSpan {
                            name: tname.to_string(),
                            kind: "struct",
                            sig: compact_signature(&raw_lines, li),
                            parent: String::new(),
                            start: lineno,
                            end,
                        });
                        continue;
                    }
                }
                if let Some(paren_pos) = trimmed.find('(') {
                    let head_toks = parse_line_tokens(&trimmed[..paren_pos]);
                    if head_toks.len() >= 2 {
                        let fname = head_toks[head_toks.len() - 1];
                        if !CONTROL_KEYWORDS.contains(&fname) {
                            let end = find_brace_span_end(&masked_lines, li);
                            let parent = if indent > 0 { active_parent.clone() } else { String::new() };
                            let sig = if parent.is_empty() {
                                compact_signature(&raw_lines, li)
                            } else {
                                format!("  {}", compact_signature(&raw_lines, li))
                            };
                            symbols.push(SymbolSpan {
                                name: fname.to_string(),
                                kind: if parent.is_empty() { "fn" } else { "method" },
                                sig,
                                parent,
                                start: lineno,
                                end,
                            });
                        }
                    }
                }
            }

            Lang::Jvm => {
                let raw_trim = raw_ln.trim();
                if raw_trim.starts_with("import ") {
                    let imp = raw_trim.trim_start_matches("import ").trim_start_matches("static ").trim_end_matches(';').trim();
                    if !imp.is_empty() {
                        imports.push(imp.to_string());
                    }
                    continue;
                }
                let toks = parse_line_tokens(trimmed);
                if toks.is_empty() {
                    continue;
                }
                if let Some(pos_kw) = toks.iter().position(|&t| matches!(t, "class" | "interface" | "enum" | "record" | "object")) {
                    if let Some(&tname) = toks.get(pos_kw + 1) {
                        let start = attach_leading_attrs(&raw_lines, li);
                        let end = find_brace_span_end(&masked_lines, li);
                        if indent <= 2 {
                            active_parent = tname.to_string();
                            parent_end = end;
                        }
                        symbols.push(SymbolSpan {
                            name: tname.to_string(),
                            kind: "class",
                            sig: compact_signature(&raw_lines, li),
                            parent: String::new(),
                            start,
                            end,
                        });
                        continue;
                    }
                }
                if let Some(paren_pos) = trimmed.find('(') {
                    let head_toks = parse_line_tokens(&trimmed[..paren_pos]);
                    if let Some(&fname) = head_toks.last() {
                        if head_toks.len() >= 2 && !CONTROL_KEYWORDS.contains(&fname) {
                            let start = attach_leading_attrs(&raw_lines, li);
                            let end = find_brace_span_end(&masked_lines, li);
                            let parent = if indent > 0 { active_parent.clone() } else { String::new() };
                            let sig = if parent.is_empty() {
                                compact_signature(&raw_lines, li)
                            } else {
                                format!("  {}", compact_signature(&raw_lines, li))
                            };
                            symbols.push(SymbolSpan {
                                name: fname.to_string(),
                                kind: if parent.is_empty() { "fn" } else { "method" },
                                sig,
                                parent,
                                start,
                                end,
                            });
                        }
                    }
                }
            }

            Lang::Shell => {
                if indent == 0 && trimmed.contains("()") {
                    let toks = parse_line_tokens(trimmed);
                    let fname = if toks.first().copied() == Some("function") {
                        toks.get(1).copied()
                    } else {
                        toks.first().copied()
                    };
                    if let Some(name) = fname {
                        let end = find_brace_span_end(&masked_lines, li);
                        symbols.push(SymbolSpan {
                            name: name.to_string(),
                            kind: "fn",
                            sig: compact_signature(&raw_lines, li),
                            parent: String::new(),
                            start: lineno,
                            end,
                        });
                    }
                }
            }
        }
    }

    Some(FileNode {
        idx,
        rel: rel.clone(),
        path,
        lang,
        line_count,
        is_test: is_test_rel(&rel),
        is_dirty,
        symbols,
        imports,
        ident_counts,
    })
}

fn detect_dirty_files(root: &Path) -> HashSet<String> {
    let mut dirty = HashSet::new();
    let output = match Command::new("git")
        .args(["status", "--porcelain", "-uno"])
        .current_dir(root)
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .output()
    {
        Ok(o) if o.status.success() => o,
        _ => return dirty,
    };
    let text = String::from_utf8_lossy(&output.stdout);
    for line in text.lines() {
        if line.len() > 3 {
            let mut entry = line[3..].trim();
            if let Some((_, rhs)) = entry.split_once(" -> ") {
                entry = rhs.trim();
            }
            dirty.insert(entry.trim_matches('"').replace('\\', "/"));
        }
    }
    dirty
}

fn discover_files(root: &Path) -> Vec<(String, PathBuf, Lang)> {
    let mut candidates: Vec<(String, PathBuf, Lang)> = Vec::new();
    let rg_out = Command::new("rg")
        .args(["--files", "--color", "never"])
        .current_dir(root)
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .output();

    if let Ok(out) = rg_out {
        if out.status.success() {
            let text = String::from_utf8_lossy(&out.stdout);
            for line in text.lines() {
                let rel = line.trim().trim_start_matches("./").replace('\\', "/");
                if rel.is_empty() || should_skip_rel(&rel) {
                    continue;
                }
                let full = root.join(&rel);
                if let Some(lang) = Lang::from_path(&full) {
                    candidates.push((rel, full, lang));
                }
            }
            candidates.sort_by(|a, b| a.0.cmp(&b.0));
            return candidates;
        }
    }

    let mut stack = vec![root.to_path_buf()];
    while let Some(dir) = stack.pop() {
        let entries = match fs::read_dir(&dir) {
            Ok(e) => e,
            Err(_) => continue,
        };
        for entry in entries.flatten() {
            let path = entry.path();
            let name = match path.file_name().and_then(|s| s.to_str()) {
                Some(n) => n,
                None => continue,
            };
            if let Ok(ft) = entry.file_type() {
                if ft.is_dir() {
                    if !name.starts_with('.') && !SKIP_DIRS.contains(&name) {
                        stack.push(path);
                    }
                } else if ft.is_file() {
                    if let Ok(rel_p) = path.strip_prefix(root) {
                        let rel = rel_p.to_string_lossy().replace('\\', "/");
                        if !should_skip_rel(&rel) {
                            if let Some(lang) = Lang::from_path(&path) {
                                candidates.push((rel, path, lang));
                            }
                        }
                    }
                }
            }
        }
    }
    candidates.sort_by(|a, b| a.0.cmp(&b.0));
    candidates
}

fn load_repo_parallel(root: &Path, dirty_boost: bool) -> Vec<FileNode> {
    let discovered = discover_files(root);
    if discovered.is_empty() {
        return Vec::new();
    }
    let dirty_set = if dirty_boost { detect_dirty_files(root) } else { HashSet::new() };
    let n = discovered.len();
    let workers = thread::available_parallelism().map(|p| p.get()).unwrap_or(4).min(n).max(1);
    let cursor = AtomicUsize::new(0);

    let mut slots: Vec<Option<FileNode>> = (0..n).map(|_| None).collect();
    let partial_batches: Vec<Vec<(usize, FileNode)>> = thread::scope(|s| {
        let mut handles = Vec::with_capacity(workers);
        for _ in 0..workers {
            let disc_ref = &discovered;
            let dirty_ref = &dirty_set;
            let cur_ref = &cursor;
            handles.push(s.spawn(move || {
                let mut local = Vec::new();
                loop {
                    let i = cur_ref.fetch_add(1, Ordering::Relaxed);
                    if i >= disc_ref.len() {
                        break;
                    }
                    let (ref rel, ref full, lang) = disc_ref[i];
                    let is_dirty = dirty_ref.contains(rel);
                    if let Some(node) = parse_file_node(0, rel.clone(), full.clone(), lang, is_dirty) {
                        local.push((i, node));
                    }
                }
                local
            }));
        }
        handles.into_iter().filter_map(|h| h.join().ok()).collect()
    });

    for batch in partial_batches {
        for (orig_i, node) in batch {
            slots[orig_i] = Some(node);
        }
    }

    let mut out = Vec::with_capacity(n);
    for mut node in slots.into_iter().flatten() {
        node.idx = out.len() as u32;
        out.push(node);
    }
    out
}

fn normalize_rel_join(base_dir: &str, rel_spec: &str) -> String {
    let mut stack: Vec<&str> = if base_dir.is_empty() {
        Vec::new()
    } else {
        base_dir.split('/').filter(|s| !s.is_empty()).collect()
    };
    for seg in rel_spec.split('/') {
        match seg {
            "" | "." => {}
            ".." => {
                stack.pop();
            }
            other => stack.push(other),
        }
    }
    stack.join("/")
}

fn build_csr_graph(
    nodes: &[FileNode],
    query_terms: &[String],
) -> (CsrGraph, Vec<HashSet<u32>>) {
    let n = nodes.len();
    let mut direct_imports: Vec<HashSet<u32>> = vec![HashSet::new(); n];
    if n == 0 {
        return (
            CsrGraph {
                n: 0,
                row_offsets: vec![0],
                col_indices: Vec::new(),
                weights: Vec::new(),
                out_sums: Vec::new(),
            },
            direct_imports,
        );
    }

    let mut rel_to_idx: HashMap<&str, u32> = HashMap::with_capacity(n);
    let mut stem_to_idxs: HashMap<&str, Vec<u32>> = HashMap::new();
    let mut crate_roots: HashMap<String, (u32, String)> = HashMap::new();
    let mut go_pkg_dirs: HashMap<&str, Vec<u32>> = HashMap::new();
    let mut sym_defs: HashMap<&str, Vec<u32>> = HashMap::new();

    for node in nodes {
        rel_to_idx.insert(node.rel.as_str(), node.idx);
        let base_name = node.rel.rsplit('/').next().unwrap_or(node.rel.as_str());
        stem_to_idxs.entry(base_name).or_default().push(node.idx);

        if node.lang == Lang::Go && !node.is_test {
            let pkg_dir = node.rel.rsplit_once('/').map(|(d, _)| d.rsplit('/').next().unwrap_or(d)).unwrap_or(".");
            go_pkg_dirs.entry(pkg_dir).or_default().push(node.idx);
        }
        if node.rel.ends_with("/src/lib.rs") || node.rel == "src/lib.rs" {
            let parts: Vec<&str> = node.rel.split('/').collect();
            if parts.len() >= 3 && parts[parts.len() - 2] == "src" {
                let crate_name = parts[parts.len() - 3].replace('-', "_");
                let c_dir = node.rel.rsplit_once('/').map(|(d, _)| d.to_string()).unwrap_or_default();
                crate_roots.insert(crate_name, (node.idx, c_dir));
            }
        }
        for sym in &node.symbols {
            if sym.parent.is_empty() && sym.name.len() >= 3 {
                let list = sym_defs.entry(sym.name.as_str()).or_default();
                if list.last().copied() != Some(node.idx) && !list.contains(&node.idx) {
                    list.push(node.idx);
                }
            }
        }
    }

    let mut q_subtokens: HashSet<String> = HashSet::new();
    for t in query_terms {
        for sub in split_identifier(t) {
            q_subtokens.insert(sub);
        }
    }

    for node in nodes {
        let cur_dir = node.rel.rsplit_once('/').map(|(d, _)| d).unwrap_or("");
        let mut targets: HashSet<u32> = HashSet::new();

        for raw in &node.imports {
            match node.lang {
                Lang::Rust => {
                    if let Some(mname) = raw.strip_prefix("mod::") {
                        for cand in [
                            format!("{cur_dir}/{mname}.rs"),
                            format!("{cur_dir}/{mname}/mod.rs"),
                            format!("{mname}.rs"),
                            format!("{mname}/mod.rs"),
                        ] {
                            let c = cand.trim_start_matches('/');
                            if let Some(&dst) = rel_to_idx.get(c) {
                                targets.insert(dst);
                            }
                        }
                        continue;
                    }
                    let mut segs = raw.split("::");
                    let head = segs.next().unwrap_or("").trim_matches(|c| c == '{' || c == '}');
                    let second = segs.next().unwrap_or("").trim_matches(|c| c == '{' || c == '}');
                    if head == "crate" {
                        let base_src = if let Some(p) = node.rel.find("/src/") {
                            &node.rel[..p + 4]
                        } else {
                            "src"
                        };
                        if !second.is_empty() {
                            for cand in [format!("{base_src}/{second}.rs"), format!("{base_src}/{second}/mod.rs")] {
                                if let Some(&dst) = rel_to_idx.get(cand.as_str()) {
                                    targets.insert(dst);
                                }
                            }
                        }
                        for rc in [format!("{base_src}/lib.rs"), format!("{base_src}/main.rs")] {
                            if let Some(&dst) = rel_to_idx.get(rc.as_str()) {
                                targets.insert(dst);
                            }
                        }
                    } else if head == "super" && !second.is_empty() {
                        let parent_dir = cur_dir.rsplit_once('/').map(|(d, _)| d).unwrap_or("");
                        for cand in [format!("{parent_dir}/{second}.rs"), format!("{parent_dir}/{second}/mod.rs")] {
                            let c = cand.trim_start_matches('/');
                            if let Some(&dst) = rel_to_idx.get(c) {
                                targets.insert(dst);
                            }
                        }
                    } else if let Some((c_idx, c_dir)) = crate_roots.get(head) {
                        targets.insert(*c_idx);
                        if !second.is_empty() {
                            for cand in [format!("{c_dir}/{second}.rs"), format!("{c_dir}/{second}/mod.rs")] {
                                if let Some(&dst) = rel_to_idx.get(cand.as_str()) {
                                    targets.insert(dst);
                                }
                            }
                        }
                    }
                }
                Lang::TsJs => {
                    if raw.starts_with('.') {
                        let joined = normalize_rel_join(cur_dir, raw);
                        for suf in ["", ".ts", ".tsx", ".js", ".jsx", ".mjs", "/index.ts", "/index.tsx", "/index.js"] {
                            let cand = format!("{joined}{suf}");
                            if let Some(&dst) = rel_to_idx.get(cand.as_str()) {
                                targets.insert(dst);
                            }
                        }
                    } else if let Some(tail) = raw.strip_prefix("@/").or_else(|| raw.strip_prefix("~/")) {
                        for pref in ["src/", "app/", ""] {
                            for suf in ["", ".ts", ".tsx", ".js", ".jsx", "/index.ts", "/index.tsx"] {
                                let cand = format!("{pref}{tail}{suf}");
                                if let Some(&dst) = rel_to_idx.get(cand.as_str()) {
                                    targets.insert(dst);
                                }
                            }
                        }
                    }
                }
                Lang::Python | Lang::Mojo => {
                    if raw.starts_with('.') {
                        let dots = raw.bytes().take_while(|&b| b == b'.').count();
                        let rem = raw[dots..].replace('.', "/");
                        let mut anc = cur_dir;
                        for _ in 0..dots.saturating_sub(1) {
                            anc = anc.rsplit_once('/').map(|(d, _)| d).unwrap_or("");
                        }
                        let base = if rem.is_empty() { anc.to_string() } else if anc.is_empty() { rem } else { format!("{anc}/{rem}") };
                        for cand in [format!("{base}.py"), format!("{base}/__init__.py"), format!("{base}.mojo")] {
                            let c = cand.trim_start_matches('/');
                            if let Some(&dst) = rel_to_idx.get(c) {
                                targets.insert(dst);
                            }
                        }
                    } else {
                        let slash = raw.replace('.', "/");
                        let parts: Vec<&str> = slash.split('/').collect();
                        for cut in (1..=parts.len()).rev() {
                            let sub = parts[..cut].join("/");
                            let mut hit = false;
                            for pref in ["", "src/"] {
                                for suf in [".py", "/__init__.py", ".mojo"] {
                                    let cand = format!("{pref}{sub}{suf}");
                                    if let Some(&dst) = rel_to_idx.get(cand.as_str()) {
                                        targets.insert(dst);
                                        hit = true;
                                    }
                                }
                            }
                            if hit {
                                break;
                            }
                        }
                    }
                }
                Lang::Go => {
                    let pkg = raw.rsplit('/').next().unwrap_or(raw.as_str());
                    if let Some(idxs) = go_pkg_dirs.get(pkg) {
                        for &dst in idxs {
                            targets.insert(dst);
                        }
                    }
                }
                Lang::Cpp => {
                    let norm = raw.replace('\\', "/");
                    if let Some(&dst) = rel_to_idx.get(norm.as_str()) {
                        targets.insert(dst);
                    } else {
                        let bname = norm.rsplit('/').next().unwrap_or(norm.as_str());
                        if let Some(idxs) = stem_to_idxs.get(bname) {
                            for &dst in idxs {
                                targets.insert(dst);
                            }
                        }
                    }
                }
                Lang::Jvm => {
                    let leaf = raw.rsplit('.').next().unwrap_or(raw.as_str());
                    for suf in [".java", ".kt"] {
                        let key = format!("{leaf}{suf}");
                        if let Some(idxs) = stem_to_idxs.get(key.as_str()) {
                            for &dst in idxs {
                                targets.insert(dst);
                            }
                        }
                    }
                }
                Lang::Shell => {}
            }
        }
        targets.remove(&node.idx);
        direct_imports[node.idx as usize] = targets;
    }

    let max_df = 6usize.max((n * 15) / 100);
    let mut eligible_syms: HashMap<&str, (&[u32], f64)> = HashMap::new();
    for (&sname, def_idxs) in &sym_defs {
        let df = def_idxs.len();
        if df > max_df {
            continue;
        }
        let low = sname.to_ascii_lowercase();
        if NOISE_SYMBOLS.contains(&low.as_str()) && df > 2 {
            continue;
        }
        let idf = (1.0 + (n as f64) / (df as f64)).ln();
        let subtoks = split_identifier(sname);
        let spec_mult = if sname.len() >= 8 || subtoks.len() >= 2 { 2.5 } else { 1.0 };
        let q_mult = if !q_subtokens.is_empty() && subtoks.iter().any(|st| q_subtokens.contains(st)) {
            8.0
        } else {
            1.0
        };
        eligible_syms.insert(sname, (def_idxs.as_slice(), idf * spec_mult * q_mult));
    }

    let mut row_offsets = Vec::with_capacity(n + 1);
    let mut col_indices = Vec::new();
    let mut weights = Vec::new();
    let mut out_sums = Vec::with_capacity(n);
    row_offsets.push(0);

    let mut row_accum: HashMap<u32, f64> = HashMap::new();
    for node in nodes {
        row_accum.clear();
        let u = node.idx;
        let dirty_mult = if node.is_dirty { 4.0 } else { 1.0 };
        let test_scale = if node.is_test { 0.35 } else { 1.0 };
        let imp_set = &direct_imports[u as usize];

        for &dst in imp_set {
            *row_accum.entry(dst).or_insert(0.0) += 3.0 * dirty_mult;
        }

        for (ident, &cnt) in &node.ident_counts {
            if let Some(&(def_idxs, sym_w)) = eligible_syms.get(ident.as_str()) {
                let tf_w = (cnt.min(16) as f64).sqrt() * sym_w * dirty_mult * test_scale;
                for &v in def_idxs {
                    if v != u {
                        let imp_boost = if imp_set.contains(&v) { 2.0 } else { 1.0 };
                        *row_accum.entry(v).or_insert(0.0) += tf_w * imp_boost;
                    }
                }
            }
        }

        let mut sorted_edges: Vec<(u32, f64)> = row_accum.drain().collect();
        sorted_edges.sort_unstable_by_key(|&(col, _)| col);
        let mut row_sum = 0.0;
        for (col, w) in sorted_edges {
            col_indices.push(col);
            weights.push(w);
            row_sum += w;
        }
        out_sums.push(row_sum);
        row_offsets.push(col_indices.len() as u32);
    }

    (
        CsrGraph {
            n,
            row_offsets,
            col_indices,
            weights,
            out_sums,
        },
        direct_imports,
    )
}

fn compute_bm25f(nodes: &[FileNode], query_terms: &[String]) -> Vec<f64> {
    let n = nodes.len();
    if n == 0 || query_terms.is_empty() {
        return vec![0.0; n];
    }
    let mut q_tokens: Vec<String> = Vec::new();
    for term in query_terms {
        for sub in split_identifier(term) {
            if !q_tokens.contains(&sub) {
                q_tokens.push(sub);
            }
        }
    }
    if q_tokens.is_empty() {
        return vec![0.0; n];
    }
    let q_set: HashSet<&str> = q_tokens.iter().map(|s| s.as_str()).collect();
    let mut doc_tf: Vec<HashMap<String, f64>> = Vec::with_capacity(n);
    let mut doc_lens: Vec<f64> = Vec::with_capacity(n);
    let mut df: HashMap<String, usize> = HashMap::new();

    for node in nodes {
        let mut weighted: HashMap<String, f64> = HashMap::new();
        let mut dlen = 0.0;
        for part in split_identifier(&node.rel) {
            *weighted.entry(part).or_insert(0.0) += 3.0;
            dlen += 3.0;
        }
        for sym in &node.symbols {
            let w = if sym.parent.is_empty() { 4.0 } else { 2.0 };
            for part in split_identifier(&sym.name) {
                *weighted.entry(part).or_insert(0.0) += w;
                dlen += w;
            }
        }
        for (ident, &cnt) in &node.ident_counts {
            let capped = (cnt.min(6)) as f64;
            for part in split_identifier(ident) {
                if q_set.contains(part.as_str()) {
                    *weighted.entry(part).or_insert(0.0) += capped;
                }
                dlen += 0.25;
            }
        }
        for qt in &q_tokens {
            if weighted.get(qt).copied().unwrap_or(0.0) > 0.0 {
                *df.entry(qt.clone()).or_insert(0) += 1;
            }
        }
        doc_tf.push(weighted);
        doc_lens.push(dlen.max(1.0));
    }

    let avg_dl: f64 = doc_lens.iter().sum::<f64>() / (n as f64);
    let k1 = 1.2;
    let b = 0.5;
    let mut scores = vec![0.0; n];

    for qt in &q_tokens {
        let df_t = df.get(qt).copied().unwrap_or(0);
        if df_t == 0 {
            continue;
        }
        let idf = (1.0 + ((n - df_t) as f64 + 0.5) / (df_t as f64 + 0.5)).ln();
        for i in 0..n {
            let tf = doc_tf[i].get(qt).copied().unwrap_or(0.0);
            if tf > 0.0 {
                let denom = tf + k1 * (1.0 - b + b * (doc_lens[i] / avg_dl));
                scores[i] += idf * ((tf * (k1 + 1.0)) / denom);
            }
        }
    }
    scores
}

fn personalized_pagerank_csr(csr: &CsrGraph, personalization: &[f64], alpha: f64, max_iter: usize) -> Vec<f64> {
    let n = csr.n;
    if n == 0 {
        return Vec::new();
    }
    let p_sum: f64 = personalization.iter().map(|&w| w.max(0.0)).sum();
    let p: Vec<f64> = if p_sum <= 0.0 {
        vec![1.0 / (n as f64); n]
    } else {
        personalization.iter().map(|&w| w.max(0.0) / p_sum).collect()
    };

    let mut rank = p.clone();
    let mut nxt = vec![0.0; n];

    for _ in 0..max_iter {
        let mut dangling_mass = 0.0;
        for u in 0..n {
            if csr.out_sums[u] <= 0.0 {
                dangling_mass += rank[u];
            }
        }
        let base_factor = (1.0 - alpha) + alpha * dangling_mass;
        for v in 0..n {
            nxt[v] = base_factor * p[v];
        }
        for u in 0..n {
            let tot = csr.out_sums[u];
            if tot <= 0.0 {
                continue;
            }
            let scale = alpha * rank[u] / tot;
            let start = csr.row_offsets[u] as usize;
            let end = csr.row_offsets[u + 1] as usize;
            for edge_i in start..end {
                let v = csr.col_indices[edge_i] as usize;
                nxt[v] += scale * csr.weights[edge_i];
            }
        }
        let diff: f64 = nxt.iter().zip(rank.iter()).map(|(a, b)| (a - b).abs()).sum();
        std::mem::swap(&mut rank, &mut nxt);
        if diff < 1e-8 {
            break;
        }
    }
    rank
}

fn rank_repo_nodes(
    nodes: &[FileNode],
    focus: &str,
    query_terms: &[String],
    dirty_boost: bool,
) -> (Vec<f64>, Vec<f64>, Vec<f64>, CsrGraph, Vec<HashSet<u32>>) {
    let n = nodes.len();
    let bm25 = compute_bm25f(nodes, query_terms);
    let max_bm25 = bm25.iter().copied().fold(0.0f64, f64::max);
    let (csr, direct_imports) = build_csr_graph(nodes, query_terms);

    let focus_trimmed = focus.trim_matches('/').to_ascii_lowercase();
    let focus_prefix = if focus_trimmed.is_empty() {
        String::new()
    } else {
        format!("{focus_trimmed}/")
    };

    let mut pers = Vec::with_capacity(n);
    for (i, node) in nodes.iter().enumerate() {
        let mut w = if node.is_test { 0.15 } else { 1.0 };
        if !focus_prefix.is_empty() && format!("{}/", node.rel.to_ascii_lowercase()).starts_with(&focus_prefix) {
            w *= 20.0;
        }
        if dirty_boost && node.is_dirty {
            w *= 8.0;
        }
        if max_bm25 > 0.0 && bm25[i] > 0.0 {
            let norm_q = bm25[i] / max_bm25;
            w += 40.0 * norm_q * norm_q;
        }
        pers.push(w);
    }

    let ppr = personalized_pagerank_csr(&csr, &pers, 0.85, 15);
    let max_ppr = ppr.iter().copied().fold(0.0f64, f64::max).max(1e-12);

    let mut combined = Vec::with_capacity(n);
    for (i, node) in nodes.iter().enumerate() {
        let mut s = ppr[i] / max_ppr;
        if max_bm25 > 0.0 && bm25[i] > 0.0 {
            s += 1.5 * (bm25[i] / max_bm25);
        }
        if !focus_prefix.is_empty() && format!("{}/", node.rel.to_ascii_lowercase()).starts_with(&focus_prefix) {
            s += 2.0;
        }
        if dirty_boost && node.is_dirty {
            s += 0.35;
        }
        combined.push(s);
    }

    (combined, ppr, bm25, csr, direct_imports)
}

fn json_escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 4);
    for ch in s.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => {
                let _ = write!(out, "\\u{:04x}", c as u32);
            }
            c => out.push(c),
        }
    }
    out
}

fn emit_line(line: &str) {
    let mut out = std::io::stdout().lock();
    if let Err(e) = writeln!(out, "{line}") {
        if e.kind() == std::io::ErrorKind::BrokenPipe {
            std::process::exit(0);
        }
    }
}

fn resolve_candidate_path(cand: &str, root: &Path) -> Option<PathBuf> {
    let p = Path::new(cand);
    if p.is_file() {
        return Some(p.to_path_buf());
    }
    let joined = root.join(cand);
    if joined.is_file() {
        return Some(joined);
    }
    None
}

fn cmd_outline(target: &str, root: &Path) -> i32 {
    let path = match resolve_candidate_path(target, root) {
        Some(p) => p,
        None => {
            eprintln!("error: file not found: {target}");
            return 1;
        }
    };
    let lang = Lang::from_path(&path).unwrap_or(Lang::Rust);
    let node = match parse_file_node(0, target.to_string(), path.clone(), lang, false) {
        Some(n) => n,
        None => {
            eprintln!("error: unable to read or parse file: {}", path.display());
            return 1;
        }
    };
    emit_line(&format!(
        "# outline: {target} ({} lines, {} symbols)",
        node.line_count,
        node.symbols.len()
    ));
    for sym in &node.symbols {
        let loc = if sym.end > sym.start {
            format!("L{}-L{}", sym.start, sym.end)
        } else {
            format!("L{}", sym.start)
        };
        let prefix = if !sym.parent.is_empty() && !sym.sig.starts_with("  ") {
            format!("{}.", sym.parent)
        } else {
            String::new()
        };
        emit_line(&format!("  {loc:<12} {prefix}{}", sym.sig));
    }
    0
}

fn parse_line_range(sel: &str) -> Option<(u32, u32)> {
    let s = sel.trim();
    let (lhs, rhs_opt) = if let Some((a, b)) = s.split_once("..") {
        (a.trim(), Some(b.trim()))
    } else if let Some((a, b)) = s.split_once('-') {
        (a.trim(), Some(b.trim()))
    } else {
        (s, None)
    };
    let start: u32 = lhs.trim_start_matches(['L', 'l']).parse().ok()?;
    let end: u32 = match rhs_opt {
        Some(r) => r.trim_start_matches(['L', 'l']).parse().ok()?,
        None => start,
    };
    Some((start.max(1), end.max(start.max(1))))
}

fn cmd_slice(spec: &str, root: &Path) -> i32 {
    let mut split_found: Option<(PathBuf, String, String)> = None;
    for (idx, ch) in spec.char_indices() {
        if ch == ':' && idx + 1 < spec.len() {
            if let Some(resolved) = resolve_candidate_path(&spec[..idx], root) {
                split_found = Some((resolved, spec[..idx].to_string(), spec[idx + 1..].trim().to_string()));
                break;
            }
        }
    }
    let (resolved, disp_path, selector) = match split_found {
        Some(t) if !t.2.is_empty() => t,
        _ => {
            eprintln!("error: invalid --slice '{spec}'; expected <file>:<symbol_or_Lstart-Lend>");
            return 1;
        }
    };

    let bytes = match fs::read(&resolved) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("error: read {}: {e}", resolved.display());
            return 1;
        }
    };
    let text = String::from_utf8_lossy(&bytes);
    let raw_lines: Vec<&str> = text.lines().collect();
    let total = raw_lines.len() as u32;
    if total == 0 {
        emit_line(&format!("# slice: {disp_path} (empty file)"));
        return 0;
    }

    let mut spans: Vec<(u32, u32, String)> = Vec::new();
    if let Some((s, e)) = parse_line_range(&selector) {
        let s_clamped = s.min(total);
        let e_clamped = e.min(total).max(s_clamped);
        spans.push((s_clamped, e_clamped, format!("L{s_clamped}-L{e_clamped}")));
    } else {
        let lang = Lang::from_path(&resolved).unwrap_or(Lang::Rust);
        let node = match parse_file_node(0, disp_path.clone(), resolved.clone(), lang, false) {
            Some(n) => n,
            None => {
                eprintln!("error: unable to parse symbols from {disp_path}");
                return 1;
            }
        };
        let norm_sel = selector.replace("::", ".");
        let (parent_sel, leaf_sel) = match norm_sel.split_once('.') {
            Some((p, m)) => (p, m),
            None => ("", norm_sel.as_str()),
        };
        for sym in &node.symbols {
            if !parent_sel.is_empty() {
                if sym.parent == parent_sel && sym.name == leaf_sel {
                    spans.push((sym.start, sym.end, format!("{}.{}", sym.parent, sym.name)));
                }
            } else if sym.name == leaf_sel {
                let lbl = if sym.parent.is_empty() {
                    sym.name.clone()
                } else {
                    format!("{}.{}", sym.parent, sym.name)
                };
                spans.push((sym.start, sym.end, lbl));
            }
        }
        if spans.is_empty() {
            let low = leaf_sel.to_ascii_lowercase();
            let mut hints: Vec<String> = Vec::new();
            for sym in &node.symbols {
                let s_low = sym.name.to_ascii_lowercase();
                if s_low.contains(&low) || low.contains(&s_low) {
                    let lbl = if sym.parent.is_empty() {
                        sym.name.clone()
                    } else {
                        format!("{}.{}", sym.parent, sym.name)
                    };
                    if !hints.contains(&lbl) {
                        hints.push(lbl);
                    }
                    if hints.len() >= 8 {
                        break;
                    }
                }
            }
            let hint_str = if hints.is_empty() {
                String::new()
            } else {
                format!(" (closest: {})", hints.join(", "))
            };
            eprintln!("error: symbol '{selector}' not found in {disp_path}{hint_str}");
            return 1;
        }
    }

    let max_end = spans.iter().map(|t| t.1).max().unwrap_or(total);
    let width = max_end.to_string().len();
    for (idx, (s_ln, e_ln, label)) in spans.iter().enumerate() {
        if idx > 0 {
            emit_line("");
        }
        let s_i = (*s_ln as usize).saturating_sub(1);
        let e_i = (*e_ln as usize).min(raw_lines.len());
        let slice_lines = &raw_lines[s_i..e_i];
        let char_sum: usize = slice_lines.iter().map(|l| l.len() + 1).sum();
        let est_tok = (char_sum / 4).max(1);
        emit_line(&format!(
            "# slice: {disp_path} [{label}] L{s_ln}-L{e_ln} ({} lines, ~{est_tok} tokens)",
            slice_lines.len()
        ));
        for (offset, &ln) in slice_lines.iter().enumerate() {
            let lno = s_i + offset + 1;
            emit_line(&format!("L{lno:>width$}: {ln}"));
        }
    }
    0
}

fn contains_word_boundary(haystack: &str, needle: &str) -> bool {
    let hb = haystack.as_bytes();
    let nb = needle.as_bytes();
    if nb.is_empty() || nb.len() > hb.len() {
        return false;
    }
    let mut start = 0;
    while let Some(pos) = haystack[start..].find(needle) {
        let abs = start + pos;
        let left_ok = abs == 0 || !is_ident_continue(hb[abs - 1]);
        let right_pos = abs + nb.len();
        let right_ok = right_pos >= hb.len() || !is_ident_continue(hb[right_pos]);
        if left_ok && right_ok {
            return true;
        }
        start = abs + 1;
    }
    false
}

fn cmd_impact(target: &str, root: &Path, max_tokens: usize) -> i32 {
    let nodes = load_repo_parallel(root, true);
    if nodes.is_empty() {
        eprintln!("error: no source files found in {}", root.display());
        return 1;
    }
    let norm_target = target.replace('\\', "/");
    let norm_sym = norm_target.replace("::", ".");
    let sym_leaf = norm_sym.rsplit('.').next().unwrap_or(&norm_sym).to_string();
    let (combined, ppr, _, _, direct_imports) = rank_repo_nodes(&nodes, "", std::slice::from_ref(&sym_leaf), true);

    let mut target_file_idxs: HashSet<u32> = HashSet::new();
    let mut def_entries: Vec<String> = Vec::new();
    let mut search_idents: HashSet<String> = HashSet::new();

    if let Some(resolved) = resolve_candidate_path(&norm_target, root) {
        if let Ok(canon_root) = root.canonicalize() {
            if let Ok(canon_f) = resolved.canonicalize() {
                if let Ok(rel_p) = canon_f.strip_prefix(&canon_root) {
                    let rel_s = rel_p.to_string_lossy().replace('\\', "/");
                    for n in &nodes {
                        if n.rel == rel_s {
                            target_file_idxs.insert(n.idx);
                            def_entries.push(format!("  {} ({} lines, {} symbols)", n.rel, n.line_count, n.symbols.len()));
                        }
                    }
                }
            }
        }
    }
    if target_file_idxs.is_empty() {
        for n in &nodes {
            if n.rel == norm_target || n.rel.ends_with(&format!("/{norm_target}")) {
                target_file_idxs.insert(n.idx);
                def_entries.push(format!("  {} ({} lines, {} symbols)", n.rel, n.line_count, n.symbols.len()));
            }
        }
    }

    if target_file_idxs.is_empty() {
        let (p_q, l_q) = norm_sym.split_once('.').unwrap_or(("", norm_sym.as_str()));
        for n in &nodes {
            for sym in &n.symbols {
                let matched = if !p_q.is_empty() {
                    sym.parent == p_q && sym.name == l_q
                } else {
                    sym.name == l_q
                };
                if matched {
                    target_file_idxs.insert(n.idx);
                    search_idents.insert(sym.name.clone());
                    def_entries.push(format!("  {}:L{}-L{}  {}", n.rel, sym.start, sym.end, sym.sig.trim()));
                }
            }
        }
        if search_idents.is_empty() {
            search_idents.insert(sym_leaf);
        }
    } else {
        for &f_idx in &target_file_idxs {
            for sym in &nodes[f_idx as usize].symbols {
                if sym.parent.is_empty() && sym.name.len() >= 3 && !NOISE_SYMBOLS.contains(&sym.name.to_ascii_lowercase().as_str()) {
                    search_idents.insert(sym.name.clone());
                }
            }
        }
    }

    let mut importers: Vec<usize> = nodes
        .iter()
        .filter(|n| !target_file_idxs.contains(&n.idx) && !direct_imports[n.idx as usize].is_disjoint(&target_file_idxs))
        .map(|n| n.idx as usize)
        .collect();
    importers.sort_by(|&a, &b| ppr[b].total_cmp(&ppr[a]).then_with(|| nodes[a].rel.cmp(&nodes[b].rel)));

    let search_vec: Vec<String> = search_idents.into_iter().collect();
    let candidate_nodes: Vec<usize> = nodes
        .iter()
        .filter(|n| {
            !target_file_idxs.contains(&n.idx)
                && search_vec.iter().any(|s| n.ident_counts.contains_key(s))
        })
        .map(|n| n.idx as usize)
        .collect();

    let workers = thread::available_parallelism().map(|p| p.get()).unwrap_or(4).min(candidate_nodes.len().max(1));
    let cursor = AtomicUsize::new(0);
    let ref_batches: Vec<Vec<(bool, f64, String)>> = thread::scope(|s| {
        let mut handles = Vec::new();
        for _ in 0..workers {
            let cand_ref = &candidate_nodes;
            let nodes_ref = &nodes;
            let search_ref = &search_vec;
            let comb_ref = &combined;
            let cur_ref = &cursor;
            handles.push(s.spawn(move || {
                let mut local = Vec::new();
                loop {
                    let pos = cur_ref.fetch_add(1, Ordering::Relaxed);
                    if pos >= cand_ref.len() {
                        break;
                    }
                    let n_idx = cand_ref[pos];
                    let node = &nodes_ref[n_idx];
                    let bytes = match fs::read(&node.path) {
                        Ok(b) => b,
                        Err(_) => continue,
                    };
                    let txt = String::from_utf8_lossy(&bytes);
                    let mut hits = 0usize;
                    for (li, raw_ln) in txt.lines().enumerate() {
                        if search_ref.iter().any(|needle| contains_word_boundary(raw_ln, needle)) {
                            let collapsed: String = raw_ln.split_whitespace().collect::<Vec<_>>().join(" ");
                            let snip: String = collapsed.chars().take(88).collect();
                            local.push((node.is_test, comb_ref[n_idx], format!("  {}:L{}: {snip}", node.rel, li + 1)));
                            hits += 1;
                            if hits >= 4 {
                                break;
                            }
                        }
                    }
                }
                local
            }));
        }
        handles.into_iter().filter_map(|h| h.join().ok()).collect()
    });

    let mut prod_refs: Vec<(f64, String)> = Vec::new();
    let mut test_refs: Vec<(f64, String)> = Vec::new();
    let mut ref_files_count = 0usize;
    for batch in ref_batches {
        let mut seen_in_batch: HashSet<String> = HashSet::new();
        for (is_t, sc, line) in batch {
            if let Some(fpart) = line.trim().split(':').next() {
                seen_in_batch.insert(fpart.to_string());
            }
            if is_t {
                test_refs.push((sc, line));
            } else {
                prod_refs.push((sc, line));
            }
        }
        ref_files_count += seen_in_batch.len();
    }

    if def_entries.is_empty() && importers.is_empty() && prod_refs.is_empty() && test_refs.is_empty() {
        eprintln!("error: no definitions, importers, or references found for '{target}'");
        return 1;
    }

    prod_refs.sort_by(|a, b| b.0.total_cmp(&a.0).then_with(|| a.1.cmp(&b.1)));
    test_refs.sort_by(|a, b| b.0.total_cmp(&a.0).then_with(|| a.1.cmp(&b.1)));

    let budget_chars = (max_tokens * 4).max(500);
    let mut out_lines = vec![format!(
        "# impact: {target} ({} defs, {} importers, {ref_files_count} referencing files)",
        def_entries.len(),
        importers.len()
    )];
    if !def_entries.is_empty() {
        out_lines.push("definitions:".to_string());
        out_lines.extend(def_entries.into_iter().take(12));
    }
    if !importers.is_empty() {
        out_lines.push(format!("importers ({}):", importers.len()));
        for &idx in importers.iter().take(15) {
            let tag = if nodes[idx].is_test { " [test]" } else { "" };
            out_lines.push(format!("  {}{tag}", nodes[idx].rel));
        }
        if importers.len() > 15 {
            out_lines.push(format!("  ... (+{} more importers)", importers.len() - 15));
        }
    }

    let mut all_refs: Vec<String> = prod_refs.iter().map(|(_, s)| s.clone()).collect();
    all_refs.extend(test_refs.iter().map(|(_, s)| format!("{s} [test]")));
    if !all_refs.is_empty() {
        out_lines.push(format!(
            "call_and_usage_sites ({} prod, {} test):",
            prod_refs.len(),
            test_refs.len()
        ));
        let mut used: usize = out_lines.iter().map(|l| l.len() + 1).sum();
        let mut shown = 0usize;
        for rline in &all_refs {
            if used + rline.len() + 1 > budget_chars {
                out_lines.push(format!("  ... ({} additional reference lines omitted)", all_refs.len() - shown));
                break;
            }
            used += rline.len() + 1;
            out_lines.push(rline.clone());
            shown += 1;
        }
    }

    emit_line(&out_lines.join("\n"));
    0
}

fn cmd_map(args: &[String]) -> i32 {
    let mut root_str = ".".to_string();
    let mut outline_arg = String::new();
    let mut slice_arg = String::new();
    let mut impact_arg = String::new();
    let mut focus_arg = String::new();
    let mut query_arg = String::new();
    let mut max_tokens: usize = 1500;
    let mut dirty_boost = true;
    let mut as_json = false;

    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                emit_line(
                    "usage: repo_map [--root DIR] [--focus SUBDIR] [--query TERMS] [--max-tokens N] [--outline FILE] [--slice FILE:SYM] [--impact TARGET] [--no-dirty-boost]",
                );
                return 0;
            }
            "--root" if i + 1 < args.len() => {
                root_str = args[i + 1].clone();
                i += 2;
            }
            "--outline" if i + 1 < args.len() => {
                outline_arg = args[i + 1].clone();
                i += 2;
            }
            "--slice" if i + 1 < args.len() => {
                slice_arg = args[i + 1].clone();
                i += 2;
            }
            "--impact" if i + 1 < args.len() => {
                impact_arg = args[i + 1].clone();
                i += 2;
            }
            "--focus" if i + 1 < args.len() => {
                focus_arg = args[i + 1].clone();
                i += 2;
            }
            "--query" if i + 1 < args.len() => {
                query_arg = args[i + 1].clone();
                i += 2;
            }
            "--max-tokens" if i + 1 < args.len() => {
                max_tokens = args[i + 1].parse().unwrap_or(1500);
                i += 2;
            }
            "--dirty-boost" => {
                dirty_boost = true;
                i += 1;
            }
            "--no-dirty-boost" => {
                dirty_boost = false;
                i += 1;
            }
            "--json" => {
                as_json = true;
                i += 1;
            }
            other => {
                if let Some(v) = other.strip_prefix("--root=") {
                    root_str = v.to_string();
                } else if let Some(v) = other.strip_prefix("--outline=") {
                    outline_arg = v.to_string();
                } else if let Some(v) = other.strip_prefix("--slice=") {
                    slice_arg = v.to_string();
                } else if let Some(v) = other.strip_prefix("--impact=") {
                    impact_arg = v.to_string();
                } else if let Some(v) = other.strip_prefix("--focus=") {
                    focus_arg = v.to_string();
                } else if let Some(v) = other.strip_prefix("--query=") {
                    query_arg = v.to_string();
                } else if let Some(v) = other.strip_prefix("--max-tokens=") {
                    max_tokens = v.parse().unwrap_or(1500);
                } else {
                    eprintln!("error: unknown argument: {other}");
                    return 2;
                }
                i += 1;
            }
        }
    }

    let root = fs::canonicalize(&root_str).unwrap_or_else(|_| PathBuf::from(&root_str));
    if !outline_arg.is_empty() {
        return cmd_outline(&outline_arg, &root);
    }
    if !slice_arg.is_empty() {
        return cmd_slice(&slice_arg, &root);
    }
    if !root.is_dir() {
        eprintln!("error: not a directory: {}", root.display());
        return 1;
    }
    if !impact_arg.is_empty() {
        return cmd_impact(&impact_arg, &root, max_tokens);
    }

    let query_terms: Vec<String> = query_arg
        .split_whitespace()
        .filter(|s| !s.is_empty())
        .map(|s| s.to_string())
        .collect();
    let nodes = load_repo_parallel(&root, dirty_boost);
    let (combined, ppr, bm25, csr, _) = rank_repo_nodes(&nodes, &focus_arg, &query_terms, dirty_boost);

    let mut order: Vec<usize> = (0..nodes.len()).collect();
    order.sort_by(|&a, &b| combined[b].total_cmp(&combined[a]).then_with(|| nodes[a].rel.cmp(&nodes[b].rel)));

    if as_json {
        let ppr_sum: f64 = ppr.iter().sum();
        let edge_count = csr.col_indices.len();
        let mut out = String::new();
        let _ = write!(
            out,
            "{{\"file_count\":{},\"edge_count\":{edge_count},\"ppr_sum\":{ppr_sum:.12},\"entries\":[",
            nodes.len()
        );
        for (pos, &idx) in order.iter().enumerate() {
            if pos > 0 {
                out.push(',');
            }
            let n = &nodes[idx];
            let _ = write!(
                out,
                "{{\"rel\":\"{}\",\"ppr\":{:.10},\"bm25\":{:.6},\"score\":{:.6},\"lines\":{},\"symbols\":{}}}",
                json_escape(&n.rel),
                ppr[idx],
                bm25[idx],
                combined[idx],
                n.line_count,
                n.symbols.len()
            );
        }
        out.push_str("]}");
        emit_line(&out);
        return 0;
    }

    let mut q_subtoks: HashSet<String> = HashSet::new();
    for qt in &query_terms {
        for sub in split_identifier(qt) {
            q_subtoks.insert(sub);
        }
    }

    let dirty_cnt = nodes.iter().filter(|n| n.is_dirty).count();
    let repo_name = root.file_name().and_then(|s| s.to_str()).unwrap_or("repo");
    let mut tags = vec![format!("{} source files", nodes.len())];
    if !query_terms.is_empty() {
        tags.push(format!("query='{}'", query_terms.join(" ")));
    }
    if !focus_arg.is_empty() {
        tags.push(format!("focus='{focus_arg}'"));
    }
    if dirty_cnt > 0 {
        tags.push(format!("{dirty_cnt} dirty"));
    }

    let budget_chars = (max_tokens * 4).max(400);
    let header = format!("# repo_map: {repo_name} ({})", tags.join(", "));
    let mut lines = vec![header];
    let mut used = lines[0].len() + 1;
    let mut shown = 0usize;

    for (rank_pos, &idx) in order.iter().enumerate() {
        let node = &nodes[idx];
        let mut methods_by_parent: HashMap<&str, Vec<&str>> = HashMap::new();
        let mut top_syms: Vec<&SymbolSpan> = Vec::new();
        let mut matched_methods: Vec<&SymbolSpan> = Vec::new();

        for sym in &node.symbols {
            if !sym.parent.is_empty() {
                if sym.kind == "method" && !sym.name.starts_with('_') {
                    methods_by_parent.entry(sym.parent.as_str()).or_default().push(sym.name.as_str());
                }
                if !q_subtoks.is_empty() && split_identifier(&sym.name).iter().any(|st| q_subtoks.contains(st)) {
                    matched_methods.push(sym);
                }
            } else {
                top_syms.push(sym);
            }
        }

        if !q_subtoks.is_empty() {
            top_syms.sort_by_key(|s| {
                let hit = split_identifier(&s.name).iter().any(|st| q_subtoks.contains(st));
                (if hit { 0 } else { 1 }, s.start)
            });
        }

        let cap = if rank_pos < 8 { 10 } else { 6 };
        let mut rendered: Vec<String> = Vec::new();
        for sym in top_syms.iter().take(cap) {
            let loc = if sym.end > sym.start {
                format!("L{}-L{}", sym.start, sym.end)
            } else {
                format!("L{}", sym.start)
            };
            let mut sig_str = sym.sig.trim().to_string();
            if matches!(sym.kind, "class" | "struct" | "trait" | "interface") {
                if let Some(ms) = methods_by_parent.get(sym.name.as_str()) {
                    let preview: Vec<&str> = ms.iter().copied().take(5).collect();
                    if !preview.is_empty() {
                        sig_str = format!("{sig_str} ({})", preview.join(", "));
                    }
                }
            }
            rendered.push(format!("{loc}:{sig_str}"));
        }
        for ms in matched_methods.iter().take(3) {
            if rendered.len() < cap + 2 {
                rendered.push(format!("L{}-L{}:{}.{}()", ms.start, ms.end, ms.parent, ms.name));
            }
        }

        let dirty_tag = if node.is_dirty { " [dirty]" } else { "" };
        let line = if !rendered.is_empty() {
            let extra = top_syms.len().saturating_sub(cap);
            let tail = if extra > 0 { format!(" (+{extra})") } else { String::new() };
            format!("{}{dirty_tag}: {}{tail}", node.rel, rendered.join(", "))
        } else {
            format!("{}{dirty_tag} ({}L)", node.rel, node.line_count)
        };

        if used + line.len() + 1 > budget_chars {
            let rem = order.len() - shown;
            lines.push(format!("... ({rem} lower-ranked files omitted; pass --query or --focus to narrow)"));
            break;
        }
        used += line.len() + 1;
        lines.push(line);
        shown += 1;
    }

    emit_line(&lines.join("\n"));
    0
}

fn strip_ansi_and_cr(raw_line: &str) -> String {
    let trimmed_cr = raw_line.trim_end_matches('\r');
    let active_seg = match trimmed_cr.rsplit('\r').find(|seg| !seg.trim().is_empty()) {
        Some(seg) => seg,
        None => "",
    };
    let bytes = active_seg.as_bytes();
    let mut out: Vec<u8> = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == 0x1b && i + 1 < bytes.len() {
            let next = bytes[i + 1];
            if next == b'[' {
                i += 2;
                while i < bytes.len() && !(0x40..=0x7e).contains(&bytes[i]) {
                    i += 1;
                }
                if i < bytes.len() {
                    i += 1;
                }
                continue;
            } else if next == b']' {
                i += 2;
                while i < bytes.len() {
                    if bytes[i] == 0x07 {
                        i += 1;
                        break;
                    }
                    if bytes[i] == 0x1b && i + 1 < bytes.len() && bytes[i + 1] == b'\\' {
                        i += 2;
                        break;
                    }
                    i += 1;
                }
                continue;
            }
        }
        out.push(bytes[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).trim_end().to_string()
}

fn is_pure_progress_bar(line: &str) -> bool {
    let t = line.trim();
    if t.is_empty() {
        return true;
    }
    let bar_chars = t.bytes().filter(|&b| matches!(b, b'=' | b'>' | b'#' | b'-' | b' ' | b'[' | b']' | b'%') || b.is_ascii_digit()).count();
    if t.len() >= 10 && bar_chars == t.len() && (t.contains('[') || t.contains('%')) {
        return true;
    }
    // Unicode block/bar progress meters (tqdm, rich, pip, hf-xet, uv, cargo, docker)
    if !is_failure_anchor(t) && !is_summary_line(t) {
        let bar_unicode = t
            .chars()
            .filter(|&c| ('\u{2580}'..='\u{259f}').contains(&c) || c == '\u{2501}' || c == '\u{2578}')
            .count();
        if (bar_unicode >= 4 && (t.contains('%') || t.contains('|') || t.contains('/')))
            || (bar_unicode >= 2 && t.contains('%') && t.contains('|'))
        {
            return true;
        }
    }
    false
}

fn is_passing_test_line(line: &str) -> bool {
    let t = line.trim_start();
    if t.starts_with("\u{2713} ")
        || t.starts_with("\u{2714} ")
        || t.starts_with("PASS ")
        || t.starts_with("PASSED ")
        || t.starts_with("[PASS]")
        || (t.starts_with("ok ") && (t.contains('\t') || t.contains("  ")))
        || (t.starts_with("test ") && t.ends_with(" ... ok"))
    {
        return true;
    }
    false
}

fn is_vendor_stack_frame(line: &str) -> bool {
    let t = line.trim_start();
    let is_frame = t.starts_with("at ") || t.starts_with("File \"") || t.starts_with("--> ") || (t.chars().next().map(|c| c.is_ascii_digit()).unwrap_or(false) && t.contains(": "));
    if !is_frame {
        return false;
    }
    t.contains("node_modules/")
        || t.contains("site-packages/")
        || t.contains("dist-packages/")
        || t.contains(".cargo/registry/")
        || t.contains("/rustc/")
        || t.contains("go/pkg/mod/")
}

fn is_failure_anchor(line: &str) -> bool {
    let t = line.trim_start();
    let low = t.to_ascii_lowercase();
    if t.starts_with("Traceback (most recent call last):")
        || t.starts_with("E   ")
        || t.starts_with("E\t")
        || t.starts_with("--- FAIL:")
        || t.starts_with("FAIL ")
        || t.starts_with("FAIL\t")
        || t.starts_with("FAILED ")
        || t.starts_with("panic:")
        || (t.starts_with("thread '") && t.contains("' panicked at"))
        || (t.starts_with("____") && t.ends_with("____"))
        || t.starts_with("error[E")
        || t.starts_with("error:")
        || t.starts_with("fatal error:")
        || t.starts_with("CMake Error")
        || t.contains(": error:")
        || t.contains(": fatal error:")
        || t.contains("error TS")
        || t.contains("AssertionError")
        || t.contains("undefined reference to")
        || t.starts_with("Expected:")
        || t.starts_with("Received:")
    {
        return true;
    }
    if (low.contains("assertion") && low.contains("failed")) || low.starts_with("error ") {
        return true;
    }
    false
}

fn is_summary_line(line: &str) -> bool {
    let low = line.to_ascii_lowercase();
    low.contains("test result:")
        || low.contains("test files")
        || (low.contains("passed") && (low.contains("failed") || low.contains(" in ")))
        || (low.starts_with("ran ") && low.contains(" test"))
        || low.starts_with("ok  \t")
        || low.contains("built in ")
        || low.contains("finished ")
        || low.contains("summary:")
}

fn drain_template_key(line: &str) -> String {
    let mut tokens: Vec<String> = Vec::new();
    for raw_tok in line.split_whitespace() {
        let clean = raw_tok.trim_matches(|c: char| matches!(c, ',' | ';' | '(' | ')' | '[' | ']' | '{' | '}' | '"' | '\''));
        let masked_tok = if clean.is_empty() {
            raw_tok.to_string()
        } else if clean.starts_with("0x") && clean.len() > 2 && clean[2..].bytes().all(|b| b.is_ascii_hexdigit()) {
            "<HEX>".to_string()
        } else if clean.len() == 36 && clean.bytes().filter(|&b| b == b'-').count() == 4 && clean.bytes().all(|b| b.is_ascii_hexdigit() || b == b'-') {
            "<UUID>".to_string()
        } else if clean.len() >= 8 && clean.bytes().all(|b| b.is_ascii_hexdigit()) && clean.bytes().any(|b| b.is_ascii_digit()) {
            "<HEX>".to_string()
        } else if clean.bytes().any(|b| b.is_ascii_digit())
            && clean
                .bytes()
                .all(|b| b.is_ascii_digit() || matches!(b, b'.' | b'-' | b':' | b'+' | b'/' | b'T' | b'Z' | b'%' | b'm' | b's' | b'u' | b'n' | b'K' | b'M' | b'G' | b'B'))
        {
            "<NUM>".to_string()
        } else {
            raw_tok.to_string()
        };
        tokens.push(masked_tok);
    }
    format!("{}:{}", tokens.len(), tokens.join(" "))
}

fn filter_command_lines(lines: &[String], exit_code: i32, max_lines: usize) -> Vec<String> {
    if lines.len() <= max_lines.min(25) {
        return lines.to_vec();
    }

    let n = lines.len();
    let mut in_error_span = vec![false; n];
    let mut py_tb_active = false;
    let mut rust_err_active = false;
    let mut tail_budget = 0usize;

    for i in 0..n {
        let ln = &lines[i];
        let t = ln.trim_start();
        if t.starts_with("Traceback (most recent call last):") {
            py_tb_active = true;
            in_error_span[i] = true;
            continue;
        }
        if py_tb_active {
            in_error_span[i] = true;
            if !ln.starts_with(' ') && !ln.starts_with('\t') && !t.is_empty() {
                py_tb_active = false;
                tail_budget = 4;
            }
            continue;
        }
        if t.starts_with("error[E") || t.starts_with("error:") || t.contains(": error:") {
            rust_err_active = true;
            in_error_span[i] = true;
            tail_budget = 10;
            continue;
        }
        if rust_err_active {
            if t.starts_with("-->") || t.starts_with('|') || t.starts_with('=') || ln.starts_with("  ") || t.chars().next().map(|c| c.is_ascii_digit()).unwrap_or(false) && t.contains(" |") {
                in_error_span[i] = true;
                continue;
            }
            rust_err_active = false;
        }
        if is_failure_anchor(ln) {
            let start_ctx = i.saturating_sub(2);
            for flag in &mut in_error_span[start_ctx..=i] {
                *flag = true;
            }
            tail_budget = 8;
            continue;
        }
        if tail_budget > 0 {
            in_error_span[i] = true;
            tail_budget -= 1;
        }
    }

    let mut passed_count = 0usize;
    let mut vendor_omitted_total = 0usize;
    let mut duplicate_clustered = 0usize;

    let mut drain_order: Vec<String> = Vec::new();
    let mut drain_info: HashMap<String, (String, usize, bool)> = HashMap::new();
    let mut error_lines: Vec<String> = Vec::new();
    let mut summary_lines: Vec<String> = Vec::new();

    let mut pending_vendor_run = 0usize;
    let mut skip_py_vendor_code = false;
    let mut last_err_idx: Option<usize> = None;

    for (i, ln) in lines.iter().enumerate() {
        if skip_py_vendor_code {
            skip_py_vendor_code = false;
            if ln.starts_with("    ") && !ln.trim_start().starts_with("File \"") {
                continue;
            }
        }
        if is_vendor_stack_frame(ln) {
            pending_vendor_run += 1;
            vendor_omitted_total += 1;
            if ln.trim_start().starts_with("File \"") {
                skip_py_vendor_code = true;
            }
            continue;
        }
        if pending_vendor_run > 0 && in_error_span[i] {
            error_lines.push(format!("  [... {pending_vendor_run} vendor frames omitted ...]"));
            pending_vendor_run = 0;
        } else {
            pending_vendor_run = 0;
        }

        if in_error_span[i] {
            if let Some(prev) = last_err_idx {
                if i > prev + 1 {
                    error_lines.push("...".to_string());
                }
            }
            error_lines.push(ln.clone());
            last_err_idx = Some(i);
            continue;
        }

        if is_passing_test_line(ln) {
            passed_count += 1;
            continue;
        }

        let is_sum = is_summary_line(ln);
        if is_sum {
            summary_lines.push(ln.clone());
        }

        let key = drain_template_key(ln);
        match drain_info.get_mut(&key) {
            Some(entry) => {
                entry.1 += 1;
                duplicate_clustered += 1;
            }
            None => {
                drain_order.push(key.clone());
                drain_info.insert(key, (ln.clone(), 1, is_sum));
            }
        }
    }

    let mut out: Vec<String> = Vec::new();
    let mut notes: Vec<String> = Vec::new();
    if passed_count > 0 {
        notes.push(format!("{passed_count} passing lines"));
    }
    if duplicate_clustered > 0 {
        notes.push(format!("{duplicate_clustered} repeated log lines"));
    }
    if vendor_omitted_total > 0 {
        notes.push(format!("{vendor_omitted_total} vendor frames"));
    }
    if !notes.is_empty() {
        out.push(format!("[collapsed: {}]", notes.join(", ")));
    }

    let clustered_non_err: Vec<String> = drain_order
        .iter()
        .filter_map(|k| {
            let (exemplar, cnt, _) = drain_info.get(k)?;
            if *cnt > 1 {
                Some(format!("[x{cnt}] {exemplar}"))
            } else {
                Some(exemplar.clone())
            }
        })
        .collect();

    if exit_code == 0 && error_lines.is_empty() {
        let mut high_multiplicity: Vec<String> = drain_order
            .iter()
            .filter_map(|k| {
                let (exemplar, cnt, is_sum) = drain_info.get(k)?;
                if *cnt >= 3 && !*is_sum {
                    Some(format!("[x{cnt}] {exemplar}"))
                } else {
                    None
                }
            })
            .take(8)
            .collect();
        out.append(&mut high_multiplicity);

        if !summary_lines.is_empty() {
            let start_s = summary_lines.len().saturating_sub(12);
            for s in &summary_lines[start_s..] {
                if !out.contains(s) {
                    out.push(s.clone());
                }
            }
        } else {
            let tail_start = clustered_non_err.len().saturating_sub(15.min(max_lines));
            for c in &clustered_non_err[tail_start..] {
                if !out.contains(c) {
                    out.push(c.clone());
                }
            }
        }
    } else if !error_lines.is_empty() {
        out.extend(error_lines);
        for s in summary_lines.iter().rev().take(4).rev() {
            if !out.contains(s) {
                out.push(s.clone());
            }
        }
    } else {
        let tail_start = clustered_non_err.len().saturating_sub(max_lines.saturating_sub(out.len()));
        out.extend_from_slice(&clustered_non_err[tail_start..]);
    }

    if out.len() > max_lines {
        let head_n = (max_lines * 3 / 5).max(8).min(max_lines.saturating_sub(2));
        let tail_n = max_lines.saturating_sub(head_n + 1).max(1);
        let omitted = out.len().saturating_sub(head_n + tail_n);
        let mut bounded = Vec::with_capacity(max_lines);
        bounded.extend_from_slice(&out[..head_n]);
        bounded.push(format!("... ({omitted} filtered lines omitted) ..."));
        bounded.extend_from_slice(&out[out.len() - tail_n..]);
        return bounded;
    }
    out
}

fn cmd_filter(args: &[String]) -> i32 {
    let mut max_lines: usize = 80;
    let mut raw_log_path = String::new();
    let mut cmd_start: Option<usize> = None;

    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "--" => {
                cmd_start = Some(i + 1);
                break;
            }
            "-h" | "--help" => {
                emit_line("usage: run_filtered [--max-lines N] [--raw-log PATH] -- <command...>");
                return 0;
            }
            "--max-lines" if i + 1 < args.len() => {
                max_lines = args[i + 1].parse().unwrap_or(80).max(5);
                i += 2;
            }
            "--raw-log" | "--log" if i + 1 < args.len() => {
                raw_log_path = args[i + 1].clone();
                i += 2;
            }
            other => {
                if let Some(v) = other.strip_prefix("--max-lines=") {
                    max_lines = v.parse().unwrap_or(80).max(5);
                    i += 1;
                } else if let Some(v) = other.strip_prefix("--raw-log=").or_else(|| other.strip_prefix("--log=")) {
                    raw_log_path = v.to_string();
                    i += 1;
                } else {
                    cmd_start = Some(i);
                    break;
                }
            }
        }
    }

    let cmd_slice = match cmd_start {
        Some(idx) if idx < args.len() => &args[idx..],
        _ => {
            eprintln!("error: pass a command after --");
            return 2;
        }
    };

    let log_path = if raw_log_path.is_empty() {
        format!("/tmp/run_filtered_{}.log", std::process::id())
    } else {
        raw_log_path
    };

    let mut child = match Command::new(&cmd_slice[0])
        .args(&cmd_slice[1..])
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
    {
        Ok(c) => c,
        Err(e) => {
            eprintln!("error: spawn '{}': {e}", cmd_slice[0]);
            return 127;
        }
    };

    let mut child_out = child.stdout.take();
    let mut child_err = child.stderr.take();

    let (out_bytes, err_bytes) = thread::scope(|s| {
        let h_out = s.spawn(move || {
            let mut buf = Vec::new();
            if let Some(ref mut r) = child_out {
                let _ = r.read_to_end(&mut buf); // ignore: best-effort pipe drain
            }
            buf
        });
        let h_err = s.spawn(move || {
            let mut buf = Vec::new();
            if let Some(ref mut r) = child_err {
                let _ = r.read_to_end(&mut buf); // ignore: best-effort pipe drain
            }
            buf
        });
        (
            h_out.join().unwrap_or_default(),
            h_err.join().unwrap_or_default(),
        )
    });

    let status = match child.wait() {
        Ok(st) => st,
        Err(e) => {
            eprintln!("error: wait '{}': {e}", cmd_slice[0]);
            return 1;
        }
    };

    let exit_code = match status.code() {
        Some(code) => code,
        None => {
            #[cfg(unix)]
            {
                use std::os::unix::process::ExitStatusExt;
                status.signal().map(|sig| 128 + sig).unwrap_or(1)
            }
            #[cfg(not(unix))]
            {
                1
            }
        }
    };

    let mut combined_raw = Vec::with_capacity(out_bytes.len() + err_bytes.len() + 1);
    combined_raw.extend_from_slice(&out_bytes);
    if !combined_raw.is_empty() && !err_bytes.is_empty() && !combined_raw.ends_with(b"\n") {
        combined_raw.push(b'\n');
    }
    combined_raw.extend_from_slice(&err_bytes);

    if let Ok(mut fh) = fs::File::create(&log_path) {
        if let Err(e) = fh.write_all(&combined_raw) {
            eprintln!("warn: write {log_path}: {e}");
        }
    }

    let raw_text = String::from_utf8_lossy(&combined_raw);
    let raw_tok = estimate_bpe_tokens(&raw_text);
    let cleaned_lines: Vec<String> = raw_text
        .split('\n')
        .map(strip_ansi_and_cr)
        .filter(|l| !l.is_empty() && !is_pure_progress_bar(l))
        .collect();

    let raw_line_cnt = raw_text.split('\n').filter(|l| !l.is_empty()).count();
    let filtered = filter_command_lines(&cleaned_lines, exit_code, max_lines);
    let filtered_joined = filtered.join("\n");
    let out_tok = estimate_bpe_tokens(&filtered_joined);
    let saved_pct = if raw_tok > 0 && out_tok < raw_tok {
        ((raw_tok - out_tok) * 100) / raw_tok
    } else {
        0
    };

    for ln in &filtered {
        emit_line(ln);
    }
    emit_line(&format!(
        "[exit={exit_code} | {raw_line_cnt}->{} lines (~{raw_tok}->~{out_tok} tok, -{saved_pct}%) | raw: {log_path}]",
        filtered.len()
    ));
    exit_code
}

fn estimate_bpe_tokens(text: &str) -> usize {
    if text.is_empty() {
        return 0;
    }
    let bytes = text.as_bytes();
    let n = bytes.len();
    let mut tok_units: usize = 0;
    let mut i = 0;
    while i < n {
        let b = bytes[i];
        if b == b' ' || b == b'\t' {
            let s = i;
            while i < n && (bytes[i] == b' ' || bytes[i] == b'\t') {
                i += 1;
            }
            if i - s >= 4 {
                tok_units += (i - s) / 4;
            }
        } else if b == b'\n' || b == b'\r' {
            while i < n && (bytes[i] == b'\n' || bytes[i] == b'\r') {
                i += 1;
            }
            tok_units += 1;
        } else if b.is_ascii_alphabetic() || b == b'_' {
            let s = i;
            i += 1;
            while i < n && (bytes[i].is_ascii_alphabetic() || bytes[i] == b'_') {
                i += 1;
            }
            tok_units += ((i - s) + 3) / 4;
        } else if b.is_ascii_digit() {
            let s = i;
            i += 1;
            while i < n && bytes[i].is_ascii_digit() {
                i += 1;
            }
            tok_units += ((i - s) + 2) / 3;
        } else if b < 0x80 {
            i += 1;
            tok_units += 1;
        } else {
            let width = if b >= 0xF0 { 4 } else if b >= 0xE0 { 3 } else if b >= 0xC0 { 2 } else { 1 };
            i = (i + width).min(n);
            tok_units += 2;
        }
    }
    tok_units.max(1)
}

struct FileProfileRow {
    display: String,
    lines: usize,
    bytes: usize,
    tokens: usize,
    tok_per_line: f64,
    flag: &'static str,
}

fn collect_profile_targets(inputs: &[String]) -> Vec<(String, PathBuf)> {
    let mut out: Vec<(String, PathBuf)> = Vec::new();
    for raw in inputs {
        let p = Path::new(raw);
        if p.is_file() {
            out.push((raw.clone(), p.to_path_buf()));
        } else if p.is_dir() {
            let mut stack = vec![p.to_path_buf()];
            let mut sub: Vec<(String, PathBuf)> = Vec::new();
            while let Some(d) = stack.pop() {
                let rd = match fs::read_dir(&d) {
                    Ok(r) => r,
                    Err(_) => continue,
                };
                for ent in rd.flatten() {
                    let ep = ent.path();
                    let name = ep.file_name().and_then(|s| s.to_str()).unwrap_or("");
                    if let Ok(ft) = ent.file_type() {
                        if ft.is_dir() {
                            if !name.starts_with('.') && !SKIP_DIRS.contains(&name) {
                                stack.push(ep);
                            }
                        } else if ft.is_file() {
                            let disp = ep.to_string_lossy().replace('\\', "/");
                            sub.push((disp, ep));
                        }
                    }
                }
            }
            sub.sort_by(|a, b| a.0.cmp(&b.0));
            out.extend(sub);
        }
    }
    out
}

fn extract_json_string_after(line: &str, key_pat: &str) -> Option<String> {
    let idx = line.find(key_pat)?;
    let rest = line[idx + key_pat.len()..].trim_start();
    let rest = rest.strip_prefix(':')?;
    let rest = rest.trim_start();
    if !rest.starts_with('"') {
        return None;
    }
    let bytes = rest.as_bytes();
    let mut out = String::new();
    let mut i = 1;
    while i < bytes.len() {
        let b = bytes[i];
        if b == b'\\' && i + 1 < bytes.len() {
            match bytes[i + 1] {
                b'"' => out.push('"'),
                b'\\' => out.push('\\'),
                b'/' => out.push('/'),
                b'n' => out.push('\n'),
                b'r' => out.push('\r'),
                b't' => out.push('\t'),
                other => out.push(other as char),
            }
            i += 2;
            continue;
        }
        if b == b'"' {
            return Some(out);
        }
        out.push(b as char);
        i += 1;
    }
    Some(out)
}

fn extract_all_json_strings_after(line: &str, key_pat: &str) -> Vec<String> {
    let mut results = Vec::new();
    let mut offset = 0;
    while let Some(rel) = line[offset..].find(key_pat) {
        let start = offset + rel + key_pat.len();
        if let Some(val) = extract_json_string_after(&line[offset + rel..], key_pat) {
            let trimmed = val.trim_matches('"').to_string();
            if !trimmed.is_empty() {
                results.push(trimmed);
            }
        }
        offset = start;
    }
    results
}

fn count_swarm_action(line: &str, action: &str) -> usize {
    // Only count action values on lines that actually reference the swarm tool.
    if !line.contains("\"swarm\"") && !line.contains("swarm(") {
        return 0;
    }
    let mut count = 0usize;
    let needle_esc = format!("\"\\\"{}\\\"\"", action);
    let needle_plain = format!("\"{}\"", action);
    let mut offset = 0;
    while let Some(rel) = line[offset..].find("\"action\"") {
        let after_key = &line[offset + rel + "\"action\"".len()..];
        let trimmed = after_key.trim_start();
        if let Some(rest) = trimmed.strip_prefix(':') {
            let v = rest.trim_start();
            if v.starts_with(&needle_esc) || v.starts_with(&needle_plain) {
                count += 1;
            }
        }
        offset += rel + "\"action\"".len();
    }
    count
}

fn extract_json_u64_after(line: &str, key_pat: &str) -> Option<u64> {
    let idx = line.find(key_pat)?;
    let rest = line[idx + key_pat.len()..].trim_start().strip_prefix(':')?.trim_start();
    let digits: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
    if digits.is_empty() {
        None
    } else {
        digits.parse().ok()
    }
}

fn profile_files_mode(inputs: &[String], top_n: usize, turns: usize, as_json: bool) -> i32 {
    let targets = collect_profile_targets(inputs);
    if targets.is_empty() {
        eprintln!("error: no readable files matched {:?}", inputs);
        return 1;
    }

    let workers = thread::available_parallelism().map(|p| p.get()).unwrap_or(4).min(targets.len()).max(1);
    let cursor = AtomicUsize::new(0);
    let batches: Vec<Vec<FileProfileRow>> = thread::scope(|s| {
        let mut handles = Vec::new();
        for _ in 0..workers {
            let t_ref = &targets;
            let c_ref = &cursor;
            handles.push(s.spawn(move || {
                let mut rows = Vec::new();
                loop {
                    let idx = c_ref.fetch_add(1, Ordering::Relaxed);
                    if idx >= t_ref.len() {
                        break;
                    }
                    let (ref disp, ref path) = t_ref[idx];
                    let bytes = match fs::read(path) {
                        Ok(b) if b.len() <= 20_000_000 => b,
                        _ => continue,
                    };
                    if bytes.iter().take(1024).any(|&b| b == 0) {
                        continue;
                    }
                    let txt = String::from_utf8_lossy(&bytes);
                    let line_cnt = txt.lines().count().max(1);
                    let tok = estimate_bpe_tokens(&txt);
                    let tpl = (tok as f64) / (line_cnt as f64);
                    let flag = if tpl > 22.0 && tok > 400 {
                        "DENSE_BLOB"
                    } else if line_cnt > 250 {
                        "SLICE_CANDIDATE"
                    } else {
                        "OK"
                    };
                    rows.push(FileProfileRow {
                        display: disp.clone(),
                        lines: line_cnt,
                        bytes: bytes.len(),
                        tokens: tok,
                        tok_per_line: tpl,
                        flag,
                    });
                }
                rows
            }));
        }
        handles.into_iter().filter_map(|h| h.join().ok()).collect()
    });

    let mut rows: Vec<FileProfileRow> = batches.into_iter().flatten().collect();
    rows.sort_by(|a, b| b.tokens.cmp(&a.tokens).then_with(|| a.display.cmp(&b.display)));

    let total_tokens: usize = rows.iter().map(|r| r.tokens).sum();
    let total_bytes: usize = rows.iter().map(|r| r.bytes).sum();
    let slice_candidates = rows.iter().filter(|r| r.flag == "SLICE_CANDIDATE").count();
    let dense_blobs = rows.iter().filter(|r| r.flag == "DENSE_BLOB").count();

    if as_json {
        let mut out = String::new();
        let _ = write!(
            out,
            "{{\"file_count\":{},\"total_bytes\":{total_bytes},\"total_tokens\":{total_tokens},\"carry_tokens_{turns}t\":{},\"slice_candidates\":{slice_candidates},\"dense_blobs\":{dense_blobs},\"top\":[",
            rows.len(),
            total_tokens * turns
        );
        for (i, r) in rows.iter().take(top_n).enumerate() {
            if i > 0 {
                out.push(',');
            }
            let _ = write!(
                out,
                "{{\"path\":\"{}\",\"lines\":{},\"bytes\":{},\"tokens\":{},\"tok_per_line\":{:.2},\"flag\":\"{}\"}}",
                json_escape(&r.display),
                r.lines,
                r.bytes,
                r.tokens,
                r.tok_per_line,
                r.flag
            );
        }
        out.push_str("]}");
        emit_line(&out);
        return 0;
    }

    emit_line(&format!(
        "# context_profiler: {} files | {} bytes | ~{} tokens (~{} carry tokens over {turns} turns)",
        rows.len(),
        total_bytes,
        total_tokens,
        total_tokens * turns
    ));
    emit_line(&format!(
        "  hotspots: {slice_candidates} SLICE_CANDIDATE (>250L, use repo_map.py --slice), {dense_blobs} DENSE_BLOB (>22 tok/L)"
    ));
    for r in rows.iter().take(top_n) {
        emit_line(&format!(
            "  {:>8} tok | {:>6}L | {:>5.1} tok/L | {:<15} | {}",
            r.tokens, r.lines, r.tok_per_line, r.flag, r.display
        ));
    }
    0
}

struct StepRecord {
    turn: usize,
    tool: String,
    target: String,
    tokens: usize,
    is_read: bool,
    all_read_targets: Vec<String>,
    is_sleep_poll: bool,
    model_switches: usize,
    is_error: bool,
}

fn profile_transcript_mode(path_str: &str, top_n: usize, as_json: bool) -> i32 {
    let fh = match fs::File::open(path_str) {
        Ok(f) => f,
        Err(e) => {
            eprintln!("error: open transcript '{path_str}': {e}");
            return 1;
        }
    };
    let reader = BufReader::new(fh);
    let mut steps: Vec<StepRecord> = Vec::new();
    let mut turn_tokens: Vec<usize> = Vec::new();
    let mut logged_input_tokens: u64 = 0;
    let mut logged_cached_tokens: u64 = 0;
    let mut logged_cache_write_tokens: u64 = 0;
    let mut additive_cache_schema = false;

    for raw_res in reader.lines() {
        let line = match raw_res {
            Ok(l) if !l.trim().is_empty() => l,
            _ => continue,
        };
        let turn_idx = turn_tokens.len() + 1;
        let est_tok = estimate_bpe_tokens(&line);
        turn_tokens.push(est_tok);

        if let Some(in_t) = extract_json_u64_after(&line, "\"input_tokens\"")
            .or_else(|| extract_json_u64_after(&line, "\"prompt_tokens\""))
        {
            logged_input_tokens += in_t;
        }
        if let Some(c_t) = extract_json_u64_after(&line, "\"cache_read_tokens\"")
            .or_else(|| extract_json_u64_after(&line, "\"cache_read_input_tokens\""))
        {
            additive_cache_schema = true;
            logged_cached_tokens += c_t;
        } else if let Some(c_t) = extract_json_u64_after(&line, "\"cached_tokens\"")
            .or_else(|| extract_json_u64_after(&line, "\"prompt_cache_hit_tokens\""))
        {
            logged_cached_tokens += c_t;
        }
        if let Some(cw_t) = extract_json_u64_after(&line, "\"cache_creation_input_tokens\"") {
            additive_cache_schema = true;
            logged_cache_write_tokens += cw_t;
        }

        let tool_name = extract_json_string_after(&line, "\"toolName\"")
            .or_else(|| extract_json_string_after(&line, "\"tool_name\""))
            .or_else(|| extract_json_string_after(&line, "\"name\""))
            .unwrap_or_else(|| {
                if line.contains("view_file") {
                    "view_file".to_string()
                } else if line.contains("run_command") {
                    "run_command".to_string()
                } else {
                    "turn".to_string()
                }
            });

        let file_target = extract_json_string_after(&line, "\"AbsolutePath\"")
            .or_else(|| extract_json_string_after(&line, "\"Path\""))
            .or_else(|| extract_json_string_after(&line, "\"file_path\""))
            .or_else(|| extract_json_string_after(&line, "\"TargetFile\""))
            .or_else(|| extract_json_string_after(&line, "\"path\""))
            .map(|s| s.trim_matches('"').to_string());

        let cmd_target = extract_json_string_after(&line, "\"CommandLine\"")
            .or_else(|| extract_json_string_after(&line, "\"command\""))
            .or_else(|| extract_json_string_after(&line, "\"cmd\""))
            .map(|s| s.trim_matches('"').to_string());

        let has_range = line.contains("\"StartLine\"") || line.contains("\"offset\"") || line.contains("\"limit\"");
        let low_tool = tool_name.to_ascii_lowercase();
        let has_edit_tool = line.contains("replace_file")
            || line.contains("write_to_file")
            || line.contains("edit_file");
        let has_read_call_name = matches!(
            low_tool.as_str(),
            "view_file" | "read" | "read_file" | "open_file" | "cat"
        ) || line.contains("\"read_file\"") || line.contains("\"view_file\"");
        let is_read_tool = has_read_call_name
            || (file_target.is_some()
                && (line.contains("\"AbsolutePath\"") || line.contains("\"file_path\""))
                && !has_edit_tool);

        // Extract read targets only from read-specific parameter keys (never TargetFile)
        // to avoid counting edit/write targets on mixed-tool turns as file reads.
        let mut all_read_targets: Vec<String> = Vec::new();
        if is_read_tool {
            let read_keys: &[&str] = if has_edit_tool {
                &["\"AbsolutePath\"", "\"Path\"", "\"file_path\""]
            } else {
                &["\"AbsolutePath\"", "\"Path\"", "\"file_path\"", "\"path\""]
            };
            for key in read_keys {
                for p in extract_all_json_strings_after(&line, key) {
                    if !all_read_targets.contains(&p) {
                        all_read_targets.push(p);
                    }
                }
            }
            if all_read_targets.is_empty() && !has_edit_tool {
                if let Some(ref ft) = file_target {
                    if !ft.is_empty() {
                        all_read_targets.push(ft.clone());
                    }
                }
            }
        }

        let mut is_sleep = false;
        if let Some(ref c) = cmd_target {
            let clow = c.to_ascii_lowercase();
            if clow.contains("sleep ") || clow.starts_with("sleep\t") {
                is_sleep = true;
            }
        }
        if low_tool == "manage_task" && line.contains("\"status\"") {
            is_sleep = true;
        }
        if count_swarm_action(&line, "status") > 0 {
            is_sleep = true;
        }
        if low_tool == "schedule" || line.contains("\"name\":\"schedule\"") || line.contains("\"name\": \"schedule\"") {
            is_sleep = true;
        }
        let model_switches = count_swarm_action(&line, "model");

        let is_err = line.contains("exited with code ") && !line.contains("exited with code 0")
            || line.contains("\"is_error\":true")
            || line.contains("\"is_error\": true");

        let mut target_desc = file_target
            .clone()
            .or_else(|| cmd_target.as_ref().map(|c| c.chars().take(72).collect()))
            .unwrap_or_default();
        if is_read_tool && has_range && !target_desc.is_empty() {
            target_desc.push_str(" [sliced]");
        }

        steps.push(StepRecord {
            turn: turn_idx,
            tool: tool_name,
            target: target_desc,
            tokens: est_tok,
            is_read: is_read_tool && file_target.is_some() && !has_range,
            all_read_targets,
            is_sleep_poll: is_sleep,
            model_switches,
            is_error: is_err,
        });
    }

    let total_turns = turn_tokens.len();
    if total_turns == 0 {
        emit_line(&format!("# context_profiler: transcript '{path_str}' is empty"));
        return 0;
    }

    let unique_tokens: usize = turn_tokens.iter().sum();
    let mut quadratic_billed: usize = 0;
    let mut running_prefix: usize = 0;
    for &t_tok in &turn_tokens {
        running_prefix += t_tok;
        quadratic_billed += running_prefix;
    }

    let mut read_map: HashMap<String, Vec<(usize, usize)>> = HashMap::new();
    let mut reread_map: HashMap<String, Vec<(usize, usize)>> = HashMap::new();
    for st in &steps {
        if st.is_read && !st.target.is_empty() {
            read_map.entry(st.target.clone()).or_default().push((st.turn, st.tokens));
        }
        for p in &st.all_read_targets {
            reread_map.entry(p.clone()).or_default().push((st.turn, st.tokens));
        }
    }

    let mut duplicate_reads: Vec<(String, usize, usize, usize)> = Vec::new();
    let mut recoverable_carry = 0usize;
    for (path_k, occurrences) in &read_map {
        if occurrences.len() >= 2 {
            let raw_dup: usize = occurrences[1..].iter().map(|&(_, tok)| tok).sum();
            let carry_dup: usize = occurrences[1..]
                .iter()
                .map(|&(t, tok)| tok * (total_turns - t + 1))
                .sum();
            recoverable_carry += carry_dup;
            duplicate_reads.push((path_k.clone(), occurrences.len(), raw_dup, carry_dup));
        }
    }
    duplicate_reads.sort_by(|a, b| b.3.cmp(&a.3));

    let mut reread_thrash: Vec<(String, usize, usize, usize)> = Vec::new();
    for (path_k, occurrences) in &reread_map {
        if occurrences.len() >= 4 {
            let raw_dup: usize = occurrences[1..].iter().map(|&(_, tok)| tok).sum();
            let carry_dup: usize = occurrences[1..]
                .iter()
                .map(|&(t, tok)| tok * (total_turns - t + 1))
                .sum();
            reread_thrash.push((path_k.clone(), occurrences.len(), raw_dup, carry_dup));
        }
    }
    reread_thrash.sort_by(|a, b| b.1.cmp(&a.1).then_with(|| b.3.cmp(&a.3)));

    let sleep_turns: Vec<usize> = steps.iter().filter(|s| s.is_sleep_poll).map(|s| s.turn).collect();
    let total_model_switches: usize = steps.iter().map(|s| s.model_switches).sum();
    let mut retry_streaks = 0usize;
    let mut prev_err = false;
    for st in &steps {
        if st.is_error && prev_err {
            retry_streaks += 1;
        }
        prev_err = st.is_error;
    }

    let mut sequential_read_runs = 0usize;
    let mut cur_read_run = 0usize;
    for st in &steps {
        if st.is_read {
            cur_read_run += 1;
        } else {
            if cur_read_run >= 3 {
                sequential_read_runs += cur_read_run - 1;
            }
            cur_read_run = 0;
        }
    }
    if cur_read_run >= 3 {
        sequential_read_runs += cur_read_run - 1;
    }

    let mut heavy_steps: Vec<(usize, usize, &StepRecord)> = steps
        .iter()
        .map(|s| {
            let carry = s.tokens * (total_turns - s.turn + 1);
            (carry, s.tokens, s)
        })
        .collect();
    heavy_steps.sort_by(|a, b| b.0.cmp(&a.0));

    for &(carry, raw_t, st) in &heavy_steps {
        if raw_t > 1500 && !st.is_read {
            recoverable_carry += (carry * 7) / 10;
        }
    }

    let total_prompt_tokens = if additive_cache_schema || logged_cached_tokens > logged_input_tokens {
        logged_input_tokens
            .saturating_add(logged_cached_tokens)
            .saturating_add(logged_cache_write_tokens)
    } else {
        logged_input_tokens
    };

    if as_json {
        let cache_ratio = if total_prompt_tokens > 0 {
            (logged_cached_tokens as f64) / (total_prompt_tokens as f64)
        } else {
            0.0
        };
        let mut out = String::new();
        let _ = write!(
            out,
            "{{\"turns\":{total_turns},\"unique_tokens\":{unique_tokens},\"quadratic_carry_tokens\":{quadratic_billed},\"recoverable_carry_tokens\":{recoverable_carry},\"duplicate_file_count\":{},\"reread_thrash_count\":{},\"sleep_poll_count\":{},\"model_switches\":{total_model_switches},\"sequential_unbatched_reads\":{sequential_read_runs},\"retry_streaks\":{retry_streaks},\"logged_cache_hit_ratio\":{cache_ratio:.4},\"duplicate_reads\":[",
            duplicate_reads.len(),
            reread_thrash.len(),
            sleep_turns.len()
        );
        for (i, (p, cnt, raw_w, car_w)) in duplicate_reads.iter().take(top_n).enumerate() {
            if i > 0 {
                out.push(',');
            }
            let _ = write!(
                out,
                "{{\"path\":\"{}\",\"count\":{cnt},\"raw_wasted\":{raw_w},\"carry_wasted\":{car_w}}}",
                json_escape(p)
            );
        }
        out.push_str("]}");
        emit_line(&out);
        return 0;
    }

    emit_line(&format!(
        "# transcript_profile: {path_str} ({total_turns} records | ~{unique_tokens} unique tok | ~{quadratic_billed} cumulative carry tok)"
    ));
    if total_prompt_tokens > 0 {
        let pct = (logged_cached_tokens * 100) / total_prompt_tokens;
        if additive_cache_schema {
            emit_line(&format!(
                "  logged_usage: uncached_in={logged_input_tokens} tok, cached={logged_cached_tokens} tok ({pct}% prefix hit)"
            ));
        } else {
            emit_line(&format!(
                "  logged_usage: input={logged_input_tokens} tok, cached={logged_cached_tokens} tok ({pct}% prefix hit)"
            ));
        }
    }
    let switch_note = if total_model_switches > 0 {
        format!(" | {total_model_switches} model switches")
    } else {
        String::new()
    };
    emit_line(&format!(
        "  diagnostics: {} duplicate full reads | {} reread thrash files | {} sleep/status polls{switch_note} | {sequential_read_runs} unbatched sequential reads | {retry_streaks} consecutive error retries",
        duplicate_reads.len(),
        reread_thrash.len(),
        sleep_turns.len()
    ));
    if !duplicate_reads.is_empty() {
        emit_line("  duplicate_file_reads (ranked by cumulative carry waste):");
        for (p, cnt, raw_w, car_w) in duplicate_reads.iter().take(top_n) {
            emit_line(&format!("    x{cnt} reads | ~{raw_w} raw tok (~{car_w} carry tok) | {p}"));
        }
    }
    if !reread_thrash.is_empty() {
        emit_line("  reread_thrash (>=4 reads of same file; use --outline once):");
        for (p, cnt, raw_w, car_w) in reread_thrash.iter().take(top_n) {
            emit_line(&format!("    x{cnt} reads | ~{raw_w} raw tok (~{car_w} carry tok) | {p}"));
        }
    }
    if !sleep_turns.is_empty() {
        let preview: Vec<String> = sleep_turns.iter().take(10).map(|t| format!("T{t}")).collect();
        emit_line(&format!("  sleep_or_status_polls: {} turns ({})", sleep_turns.len(), preview.join(", ")));
    }
    emit_line("  top_carry_cost_steps (tokens * remaining_turns):");
    for &(carry, raw_t, st) in heavy_steps.iter().take(top_n) {
        let tgt = if st.target.is_empty() { "-" } else { st.target.as_str() };
        emit_line(&format!(
            "    T{:<4} {:<16} ~{:>7} tok (~{:>9} carry) | {}",
            st.turn, st.tool, raw_t, carry, tgt
        ));
    }
    0
}

fn cmd_profile(args: &[String]) -> i32 {
    let mut files: Vec<String> = Vec::new();
    let mut transcript = String::new();
    let mut top_n: usize = 10;
    let mut turns: usize = 20;
    let mut as_json = false;
    let mut collecting_files = false;

    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                emit_line(
                    "usage:\n  context_profiler --files <paths...> [--top N] [--turns 20] [--json]\n  context_profiler --transcript <session.jsonl> [--top N] [--json]",
                );
                return 0;
            }
            "--files" => {
                collecting_files = true;
                i += 1;
            }
            "--transcript" if i + 1 < args.len() => {
                collecting_files = false;
                transcript = args[i + 1].clone();
                i += 2;
            }
            "--top" if i + 1 < args.len() => {
                collecting_files = false;
                top_n = args[i + 1].parse().unwrap_or(10).max(1);
                i += 2;
            }
            "--turns" if i + 1 < args.len() => {
                collecting_files = false;
                turns = args[i + 1].parse().unwrap_or(20).max(1);
                i += 2;
            }
            "--json" => {
                collecting_files = false;
                as_json = true;
                i += 1;
            }
            other => {
                if let Some(v) = other.strip_prefix("--transcript=") {
                    collecting_files = false;
                    transcript = v.to_string();
                } else if let Some(v) = other.strip_prefix("--top=") {
                    collecting_files = false;
                    top_n = v.parse().unwrap_or(10).max(1);
                } else if let Some(v) = other.strip_prefix("--turns=") {
                    collecting_files = false;
                    turns = v.parse().unwrap_or(20).max(1);
                } else if collecting_files || !other.starts_with('-') {
                    files.push(other.to_string());
                } else {
                    eprintln!("error: unknown argument: {other}");
                    return 2;
                }
                i += 1;
            }
        }
    }

    if !transcript.is_empty() {
        return profile_transcript_mode(&transcript, top_n, as_json);
    }
    if !files.is_empty() {
        return profile_files_mode(&files, top_n, turns, as_json);
    }
    eprintln!("error: specify --files <paths...> or --transcript <jsonl_path>");
    2
}

fn main() {
    let raw_args: Vec<String> = env::args().skip(1).collect();
    if raw_args.is_empty() || raw_args[0] == "-h" || raw_args[0] == "--help" {
        emit_line("usage: token_lean_core <map|outline|slice|impact|filter|profile> [options]");
        return;
    }

    let sub = raw_args[0].as_str();
    let rest = &raw_args[1..];
    let code = match sub {
        "map" => cmd_map(rest),
        "outline" => {
            if rest.is_empty() {
                eprintln!("error: outline requires a file path");
                2
            } else if rest[0].starts_with('-') {
                cmd_map(rest)
            } else {
                let mut forwarded = vec!["--outline".to_string(), rest[0].clone()];
                forwarded.extend_from_slice(&rest[1..]);
                cmd_map(&forwarded)
            }
        }
        "slice" => {
            if rest.is_empty() {
                eprintln!("error: slice requires <file>:<symbol_or_range>");
                2
            } else if rest[0].starts_with('-') {
                cmd_map(rest)
            } else {
                let mut forwarded = vec!["--slice".to_string(), rest[0].clone()];
                forwarded.extend_from_slice(&rest[1..]);
                cmd_map(&forwarded)
            }
        }
        "impact" => {
            if rest.is_empty() {
                eprintln!("error: impact requires <symbol_or_path>");
                2
            } else if rest[0].starts_with('-') {
                cmd_map(rest)
            } else {
                let mut forwarded = vec!["--impact".to_string(), rest[0].clone()];
                forwarded.extend_from_slice(&rest[1..]);
                cmd_map(&forwarded)
            }
        }
        "filter" => cmd_filter(rest),
        "profile" => cmd_profile(rest),
        other => {
            eprintln!("error: unknown subcommand '{other}'");
            2
        }
    };
    std::process::exit(code);
}
