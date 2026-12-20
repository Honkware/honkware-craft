// Multi-threaded zero-crate repo calibration, forensic audit, and Hawkes commit scheduler.
// Compiles offline via `rustc -C opt-level=3 --edition 2021`.

use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::env;
use std::fmt::Write as _;
use std::fs;
use std::io::{self, Write as _};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::thread;
use std::time::{SystemTime, UNIX_EPOCH};

fn write_stdout_line(buf: &str) {
    let stdout = io::stdout();
    let mut handle = stdout.lock();
    if let Err(err) = handle.write_all(buf.as_bytes()).and_then(|()| handle.write_all(b"\n")) {
        if err.kind() != io::ErrorKind::BrokenPipe {
            eprintln!("error: write stdout: {err}");
        }
    }
}

const SKIP_DIRS: &[&str] = &[
    ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build",
    "target", ".venv", "venv", "__pycache__", ".mypy_cache", ".pytest_cache",
    ".next", ".nuxt", "coverage", ".ruff_cache",
];

const SKIP_SUFFIXES: &[&str] = &[
    ".lock", ".min.js", ".min.css", ".map", ".svg", ".png", ".jpg", ".jpeg",
    ".gif", ".webp", ".ico", ".pdf", ".wasm", ".so", ".dylib", ".dll", ".a",
    ".o", ".pyc", ".whl", ".zip", ".tar", ".gz", ".xz", ".safetensors", ".gguf",
    ".bin", ".pt", ".pth", ".onnx",
];

const CODE_EXTS: &[&str] = &[
    "py", "mojo", "rs", "go", "ts", "tsx", "js", "jsx", "mjs", "cjs",
    "c", "h", "cc", "cpp", "hpp", "zig", "odin", "java", "kt", "swift",
    "rb", "php", "sh", "bash", "zsh", "sql", "tf",
];

const DOC_EXTS: &[&str] = &["md", "rst", "txt", "adoc"];
const HASH_COMMENT_EXTS: &[&str] = &["py", "mojo", "rb", "sh", "bash", "zsh", "tf"];
const SLASH_COMMENT_EXTS: &[&str] = &[
    "rs", "go", "ts", "tsx", "js", "jsx", "mjs", "cjs",
    "c", "h", "cc", "cpp", "hpp", "zig", "odin", "java", "kt", "swift", "php",
];
const JS_TS_EXTS: &[&str] = &["ts", "tsx", "js", "jsx", "mjs", "cjs"];
const MAX_DEPS: usize = 30;

const WATCHWORDS: &[&str] = &[
    concat!("del", "ve"),
    concat!("cru", "cial"),
    concat!("tape", "stry"),
    concat!("pivo", "tal"),
    concat!("show", "case"),
    concat!("testa", "ment"),
    concat!("under", "score"),
    concat!("under", "scores"),
    concat!("vib", "rant"),
    concat!("fos", "ter"),
    concat!("en", "hance"),
    concat!("leve", "rage"),
    concat!("multi", "faceted"),
    concat!("seam", "lessly"),
    concat!("rob", "ustly"),
    concat!("compre", "hensive"),
    concat!("stream", "line"),
    concat!("em", "power"),
    concat!("ele", "vate"),
    concat!("har", "ness"),
    concat!("un", "lock"),
    concat!("cutting-", "edge"),
    concat!("next-", "generation"),
    concat!("game-", "changer"),
    concat!("battle-", "tested"),
];

const COMMENT_WATCHWORDS: &[&str] = &[
    concat!("rob", "ustly"),
    concat!("seam", "lessly"),
    concat!("grace", "fully"),
];

const TEACHER_MARKERS: &[&str] = &[
    concat!("No", "te:"),
    concat!("Impor", "tant:"),
];

const COMMIT_CLICHE_WORDS: &[&str] = &[
    concat!("compre", "hensive"),
    concat!("seam", "lessly"),
    concat!("rob", "ustly"),
    concat!("stream", "line"),
];

const RS_FMT_CALLEES: &[&str] = &[
    "write", "writeln", "fmt::write", "std::fmt::write", "core::fmt::write",
    "libc::madvise", "libc::posix_fadvise", "libc::mlock", "libc::munlock", "libc::prctl",
];

const GO_FMT_CALLEES: &[&str] = &[
    "fmt.Print", "fmt.Println", "fmt.Printf",
    "fmt.Fprint", "fmt.Fprintln", "fmt.Fprintf",
    "buf.Write", "buf.WriteString", "buf.WriteByte", "buf.WriteRune",
    "b.Write", "b.WriteString", "b.WriteByte", "b.WriteRune",
    "w.Write",
];

#[derive(Clone)]
enum JsonVal {
    Null,
    Bool(bool),
    Int(i64),
    Num(f64),
    Str(String),
    Arr(Vec<JsonVal>),
    Obj(Vec<(String, JsonVal)>),
}

impl JsonVal {
    fn as_str(&self) -> Option<&str> {
        match self {
            JsonVal::Str(s) => Some(s.as_str()),
            _ => None,
        }
    }

    fn as_obj(&self) -> Option<&[(String, JsonVal)]> {
        match self {
            JsonVal::Obj(entries) => Some(entries.as_slice()),
            _ => None,
        }
    }

    fn as_arr(&self) -> Option<&[JsonVal]> {
        match self {
            JsonVal::Arr(items) => Some(items.as_slice()),
            _ => None,
        }
    }

    fn get(&self, key: &str) -> Option<&JsonVal> {
        let entries = self.as_obj()?;
        for (k, v) in entries {
            if k == key {
                return Some(v);
            }
        }
        None
    }

    fn write_pretty(&self, out: &mut String, indent: usize) {
        match self {
            JsonVal::Null => out.push_str("null"),
            JsonVal::Bool(b) => out.push_str(if *b { "true" } else { "false" }),
            JsonVal::Int(v) => {
                let _ = write!(out, "{v}"); // ignore: fmt::Write on String is infallible
            }
            JsonVal::Num(v) => {
                if v.is_finite() {
                    let _ = write!(out, "{v:?}"); // ignore: fmt::Write on String is infallible
                } else {
                    out.push_str("null");
                }
            }
            JsonVal::Str(s) => push_json_str(out, s),
            JsonVal::Arr(items) => {
                if items.is_empty() {
                    out.push_str("[]");
                    return;
                }
                let all_scalar = items.iter().all(|x| {
                    matches!(x, JsonVal::Null | JsonVal::Bool(_) | JsonVal::Int(_) | JsonVal::Num(_) | JsonVal::Str(_))
                });
                if all_scalar && items.len() <= 4 {
                    out.push('[');
                    for (idx, it) in items.iter().enumerate() {
                        if idx > 0 {
                            out.push_str(", ");
                        }
                        it.write_pretty(out, indent);
                    }
                    out.push(']');
                    return;
                }
                out.push_str("[\n");
                for (idx, it) in items.iter().enumerate() {
                    for _ in 0..(indent + 2) {
                        out.push(' ');
                    }
                    it.write_pretty(out, indent + 2);
                    if idx + 1 < items.len() {
                        out.push(',');
                    }
                    out.push('\n');
                }
                for _ in 0..indent {
                    out.push(' ');
                }
                out.push(']');
            }
            JsonVal::Obj(entries) => {
                if entries.is_empty() {
                    out.push_str("{}");
                    return;
                }
                out.push_str("{\n");
                for (idx, (k, v)) in entries.iter().enumerate() {
                    for _ in 0..(indent + 2) {
                        out.push(' ');
                    }
                    push_json_str(out, k);
                    out.push_str(": ");
                    v.write_pretty(out, indent + 2);
                    if idx + 1 < entries.len() {
                        out.push(',');
                    }
                    out.push('\n');
                }
                for _ in 0..indent {
                    out.push(' ');
                }
                out.push('}');
            }
        }
    }
}

fn push_json_str(out: &mut String, s: &str) {
    out.push('"');
    for ch in s.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => {
                let _ = write!(out, "\\u{:04x}", c as u32); // ignore: fmt::Write on String is infallible
            }
            c => out.push(c),
        }
    }
    out.push('"');
}

fn strip_jsonc(raw: &str) -> String {
    let bytes = raw.as_bytes();
    let n = bytes.len();
    let mut no_comments = Vec::with_capacity(n);
    let mut i = 0;
    let mut in_str = false;
    while i < n {
        let ch = bytes[i];
        if in_str {
            no_comments.push(ch);
            if ch == b'\\' && i + 1 < n {
                no_comments.push(bytes[i + 1]);
                i += 2;
                continue;
            }
            if ch == b'"' {
                in_str = false;
            }
            i += 1;
            continue;
        }
        if ch == b'"' {
            in_str = true;
            no_comments.push(ch);
            i += 1;
        } else if ch == b'/' && i + 1 < n && bytes[i + 1] == b'/' {
            i += 2;
            while i < n && bytes[i] != b'\n' {
                i += 1;
            }
        } else if ch == b'/' && i + 1 < n && bytes[i + 1] == b'*' {
            i += 2;
            while i + 1 < n && !(bytes[i] == b'*' && bytes[i + 1] == b'/') {
                i += 1;
            }
            i = (i + 2).min(n);
        } else {
            no_comments.push(ch);
            i += 1;
        }
    }
    let cleaned = String::from_utf8_lossy(&no_comments);
    let cbytes = cleaned.as_bytes();
    let mut out = Vec::with_capacity(cbytes.len());
    let mut j = 0;
    in_str = false;
    while j < cbytes.len() {
        let b = cbytes[j];
        if in_str {
            out.push(b);
            if b == b'\\' && j + 1 < cbytes.len() {
                out.push(cbytes[j + 1]);
                j += 2;
                continue;
            }
            if b == b'"' {
                in_str = false;
            }
            j += 1;
            continue;
        }
        if b == b'"' {
            in_str = true;
            out.push(b);
            j += 1;
            continue;
        }
        if b == b',' {
            let mut k = j + 1;
            while k < cbytes.len() && cbytes[k].is_ascii_whitespace() {
                k += 1;
            }
            if k < cbytes.len() && (cbytes[k] == b'}' || cbytes[k] == b']') {
                j += 1;
                continue;
            }
        }
        out.push(b);
        j += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

struct JsonParser<'a> {
    bytes: &'a [u8],
    pos: usize,
}

impl<'a> JsonParser<'a> {
    fn parse(src: &'a str) -> Option<JsonVal> {
        let mut p = Self { bytes: src.as_bytes(), pos: 0 };
        let val = p.parse_val()?;
        p.skip_ws();
        if p.pos == p.bytes.len() { Some(val) } else { None }
    }

    fn skip_ws(&mut self) {
        while self.pos < self.bytes.len() && self.bytes[self.pos].is_ascii_whitespace() {
            self.pos += 1;
        }
    }

    fn parse_val(&mut self) -> Option<JsonVal> {
        self.skip_ws();
        let b = *self.bytes.get(self.pos)?;
        match b {
            b'"' => self.parse_string().map(JsonVal::Str),
            b'{' => self.parse_obj(),
            b'[' => self.parse_arr(),
            b't' if self.bytes[self.pos..].starts_with(b"true") => {
                self.pos += 4;
                Some(JsonVal::Bool(true))
            }
            b'f' if self.bytes[self.pos..].starts_with(b"false") => {
                self.pos += 5;
                Some(JsonVal::Bool(false))
            }
            b'n' if self.bytes[self.pos..].starts_with(b"null") => {
                self.pos += 4;
                Some(JsonVal::Null)
            }
            b'-' | b'0'..=b'9' => self.parse_num(),
            _ => None,
        }
    }

    fn parse_string(&mut self) -> Option<String> {
        if self.bytes.get(self.pos) != Some(&b'"') {
            return None;
        }
        self.pos += 1;
        let mut out = String::new();
        while self.pos < self.bytes.len() {
            let b = self.bytes[self.pos];
            if b == b'"' {
                self.pos += 1;
                return Some(out);
            }
            if b == b'\\' {
                self.pos += 1;
                let esc = *self.bytes.get(self.pos)?;
                self.pos += 1;
                match esc {
                    b'"' => out.push('"'),
                    b'\\' => out.push('\\'),
                    b'/' => out.push('/'),
                    b'n' => out.push('\n'),
                    b'r' => out.push('\r'),
                    b't' => out.push('\t'),
                    b'b' => out.push('\x08'),
                    b'f' => out.push('\x0c'),
                    b'u' => {
                        let hex_bytes = self.bytes.get(self.pos..self.pos + 4)?;
                        let hex_str = std::str::from_utf8(hex_bytes).ok()?;
                        let code = u32::from_str_radix(hex_str, 16).ok()?;
                        self.pos += 4;
                        if let Some(c) = char::from_u32(code) {
                            out.push(c);
                        }
                    }
                    other => out.push(other as char),
                }
                continue;
            }
            let s = std::str::from_utf8(&self.bytes[self.pos..]).ok()?;
            let ch = s.chars().next()?;
            out.push(ch);
            self.pos += ch.len_utf8();
        }
        None
    }

    fn parse_num(&mut self) -> Option<JsonVal> {
        let start = self.pos;
        if self.bytes.get(self.pos) == Some(&b'-') {
            self.pos += 1;
        }
        while self.pos < self.bytes.len() {
            let b = self.bytes[self.pos];
            if b.is_ascii_digit() || matches!(b, b'.' | b'e' | b'E' | b'+' | b'-') {
                self.pos += 1;
            } else {
                break;
            }
        }
        let s = std::str::from_utf8(&self.bytes[start..self.pos]).ok()?;
        let v: f64 = s.parse().ok()?;
        Some(JsonVal::Num(v))
    }

    fn parse_arr(&mut self) -> Option<JsonVal> {
        self.pos += 1;
        let mut items = Vec::new();
        self.skip_ws();
        if self.bytes.get(self.pos) == Some(&b']') {
            self.pos += 1;
            return Some(JsonVal::Arr(items));
        }
        loop {
            items.push(self.parse_val()?);
            self.skip_ws();
            match self.bytes.get(self.pos) {
                Some(b',') => self.pos += 1,
                Some(b']') => {
                    self.pos += 1;
                    return Some(JsonVal::Arr(items));
                }
                _ => return None,
            }
        }
    }

    fn parse_obj(&mut self) -> Option<JsonVal> {
        self.pos += 1;
        let mut entries = Vec::new();
        self.skip_ws();
        if self.bytes.get(self.pos) == Some(&b'}') {
            self.pos += 1;
            return Some(JsonVal::Obj(entries));
        }
        loop {
            self.skip_ws();
            let key = self.parse_string()?;
            self.skip_ws();
            if self.bytes.get(self.pos) != Some(&b':') {
                return None;
            }
            self.pos += 1;
            let val = self.parse_val()?;
            entries.push((key, val));
            self.skip_ws();
            match self.bytes.get(self.pos) {
                Some(b',') => self.pos += 1,
                Some(b'}') => {
                    self.pos += 1;
                    return Some(JsonVal::Obj(entries));
                }
                _ => return None,
            }
        }
    }
}

fn should_skip_rel(rel: &str) -> bool {
    let fname = rel.rsplit('/').next().unwrap_or(rel);
    let low = fname.to_ascii_lowercase();
    if SKIP_SUFFIXES.iter().any(|s| low.ends_with(s)) {
        return true;
    }
    rel.split('/').any(|seg| SKIP_DIRS.contains(&seg))
}

fn is_code_ext(ext: &str) -> bool {
    CODE_EXTS.contains(&ext)
}

fn ext_lower(path: &Path) -> String {
    path.extension()
        .and_then(|e| e.to_str())
        .map(|s| s.to_ascii_lowercase())
        .unwrap_or_default()
}

fn discover_files(root: &Path, include_hidden: bool) -> Vec<(String, PathBuf)> {
    let mut cmd = Command::new("rg");
    cmd.arg("--files").arg("--null");
    if include_hidden {
        cmd.arg("--hidden");
    }
    cmd.arg("-g").arg("!.git").arg("-g").arg("!.git/**");
    cmd.current_dir(root).stdin(Stdio::null()).stderr(Stdio::null());

    if let Ok(out) = cmd.output() {
        if out.status.success() {
            let mut seen = HashSet::new();
            let mut results = Vec::new();
            for chunk in out.stdout.split(|&b| b == 0) {
                if chunk.is_empty() {
                    continue;
                }
                if let Ok(raw_rel) = std::str::from_utf8(chunk) {
                    let rel = raw_rel.strip_prefix("./").unwrap_or(raw_rel).to_string();
                    if rel.is_empty() || should_skip_rel(&rel) || !seen.insert(rel.clone()) {
                        continue;
                    }
                    let full = root.join(&rel);
                    if full.is_file() {
                        results.push((rel, full));
                    }
                }
            }
            results.sort_by(|a, b| a.0.cmp(&b.0));
            return results;
        }
    }

    // Fallback recursive directory walk when `rg` is unavailable or fails.
    let mut results = Vec::new();
    let mut stack = vec![root.to_path_buf()];
    while let Some(dir) = stack.pop() {
        let Ok(entries) = fs::read_dir(&dir) else {
            continue;
        };
        for entry in entries.flatten() {
            let p = entry.path();
            let name = entry.file_name();
            let name_s = name.to_string_lossy();
            if p.is_dir() {
                if SKIP_DIRS.contains(&name_s.as_ref()) {
                    continue;
                }
                stack.push(p);
            } else if p.is_file() {
                if let Ok(rel_p) = p.strip_prefix(root) {
                    let rel = rel_p.to_string_lossy().replace('\\', "/");
                    if !should_skip_rel(&rel) {
                        results.push((rel, p));
                    }
                }
            }
        }
    }
    results.sort_by(|a, b| a.0.cmp(&b.0));
    results
}

fn run_cmd_capture(program: &str, args: &[&str], cwd: &Path) -> Option<(i32, String)> {
    let out = Command::new(program)
        .args(args)
        .current_dir(cwd)
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .output()
        .ok()?;
    let code = out.status.code().unwrap_or(1);
    let txt = String::from_utf8_lossy(&out.stdout).into_owned();
    Some((code, txt))
}

fn worker_threads(work_items: usize) -> usize {
    let hw = thread::available_parallelism().map(|n| n.get()).unwrap_or(4);
    hw.min(work_items.max(1)).min(16)
}

fn is_ident_char(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_'
}

fn contains_word_ci(haystack_low: &str, word: &str) -> bool {
    let hb = haystack_low.as_bytes();
    let wb = word.as_bytes();
    if wb.is_empty() || hb.len() < wb.len() {
        return false;
    }
    let mut start = 0;
    while let Some(pos) = haystack_low[start..].find(word) {
        let abs = start + pos;
        let end = abs + wb.len();
        let left_ok = abs == 0 || !is_ident_char(hb[abs - 1]);
        let right_ok = end == hb.len() || !is_ident_char(hb[end]);
        if left_ok && right_ok {
            return true;
        }
        start = abs + 1;
    }
    false
}

fn compute_line_starts(text: &str) -> Vec<usize> {
    let mut starts = vec![0usize];
    for (i, b) in text.bytes().enumerate() {
        if b == b'\n' {
            starts.push(i + 1);
        }
    }
    starts
}

fn byte_to_line(line_starts: &[usize], pos: usize) -> usize {
    line_starts.partition_point(|&s| s <= pos)
}

fn is_test_file(rel: &str) -> bool {
    let low = rel.to_ascii_lowercase();
    for seg in low.split('/') {
        if matches!(seg, "tests" | "test" | "__tests__" | "benches") {
            return true;
        }
    }
    let fname = low.rsplit('/').next().unwrap_or(&low);
    fname.starts_with("test_")
        || [
            "_test.py", "_test.go", "_test.rs",
            ".test.ts", ".test.tsx", ".test.js",
            ".spec.ts", ".spec.tsx", ".spec.js",
        ]
        .iter()
        .any(|suf| fname.ends_with(suf))
}

// Common source masker and comment extractor

fn extract_comments_and_masked(text: &str, ext: &str) -> (Vec<(usize, String)>, String) {
    let bytes = text.as_bytes();
    let n = bytes.len();
    let mut masked = vec![b' '; n];
    let mut comments = Vec::new();
    let use_hash = HASH_COMMENT_EXTS.contains(&ext);
    let use_slash = SLASH_COMMENT_EXTS.contains(&ext);
    let use_sql = ext == "sql";
    let is_py_or_mojo = ext == "py" || ext == "mojo";
    let is_rs = ext == "rs";

    let mut i = 0usize;
    let mut lineno = 1usize;

    while i < n {
        let ch = bytes[i];
        if ch == b'\n' {
            masked[i] = b'\n';
            lineno += 1;
            i += 1;
            continue;
        }

        if is_py_or_mojo && i + 2 < n {
            let q = bytes[i];
            if (q == b'"' || q == b'\'') && bytes[i + 1] == q && bytes[i + 2] == q {
                i += 3;
                while i < n {
                    if bytes[i] == b'\\' && i + 1 < n {
                        if bytes[i + 1] == b'\n' {
                            masked[i + 1] = b'\n';
                            lineno += 1;
                        }
                        i += 2;
                        continue;
                    }
                    if bytes[i] == b'\n' {
                        masked[i] = b'\n';
                        lineno += 1;
                        i += 1;
                        continue;
                    }
                    if i + 2 < n && bytes[i] == q && bytes[i + 1] == q && bytes[i + 2] == q {
                        i += 3;
                        break;
                    }
                    i += 1;
                }
                continue;
            }
        }

        if is_rs && (ch == b'r' || (ch == b'b' && i + 1 < n && bytes[i + 1] == b'r')) {
            let r_pos = if ch == b'b' { i + 1 } else { i };
            let prev_ident = i > 0 && is_ident_char(bytes[i - 1]);
            if !prev_ident {
                let mut hashes = 0usize;
                let mut k = r_pos + 1;
                while k < n && bytes[k] == b'#' {
                    hashes += 1;
                    k += 1;
                }
                if k < n && bytes[k] == b'"' {
                    i = k + 1;
                    while i < n {
                        if bytes[i] == b'\n' {
                            masked[i] = b'\n';
                            lineno += 1;
                            i += 1;
                        } else if bytes[i] == b'"'
                            && i + hashes < n
                            && bytes[i + 1..i + 1 + hashes].iter().all(|&b| b == b'#')
                        {
                            i += 1 + hashes;
                            break;
                        } else {
                            i += 1;
                        }
                    }
                    continue;
                }
            }
        }

        if ch == b'"' || ch == b'\'' || ch == b'`' {
            if is_rs && ch == b'\'' {
                let is_char_lit = (i + 2 < n && bytes[i + 1] == b'\\' && (i + 3 < n && bytes[i + 3] == b'\'' || i + 4 < n))
                    || (i + 2 < n && bytes[i + 1] != b'\'' && bytes[i + 1] != b'\n' && bytes[i + 2] == b'\'');
                if !is_char_lit {
                    masked[i] = ch;
                    i += 1;
                    continue;
                }
            }
            let quote = ch;
            i += 1;
            while i < n {
                let c = bytes[i];
                if c == b'\\' && i + 1 < n {
                    if bytes[i + 1] == b'\n' {
                        masked[i + 1] = b'\n';
                        lineno += 1;
                    }
                    i += 2;
                    continue;
                }
                if c == b'\n' {
                    masked[i] = b'\n';
                    lineno += 1;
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

        if (use_hash && ch == b'#')
            || (use_slash && ch == b'/' && i + 1 < n && bytes[i + 1] == b'/')
            || (use_sql && ch == b'-' && i + 1 < n && bytes[i + 1] == b'-')
        {
            let start = i;
            while i < n && bytes[i] != b'\n' {
                i += 1;
            }
            if let Some(s) = text.get(start..i) {
                comments.push((lineno, s.to_string()));
            }
            continue;
        }

        if (use_slash || use_sql) && ch == b'/' && i + 1 < n && bytes[i + 1] == b'*' {
            let start = i;
            let start_line = lineno;
            i += 2;
            while i < n {
                if bytes[i] == b'*' && i + 1 < n && bytes[i + 1] == b'/' {
                    i += 2;
                    break;
                }
                if bytes[i] == b'\n' {
                    masked[i] = b'\n';
                    lineno += 1;
                }
                i += 1;
            }
            if let Some(s) = text.get(start..i) {
                comments.push((start_line, s.to_string()));
            }
            continue;
        }

        masked[i] = ch;
        i += 1;
    }

    let masked_str = String::from_utf8(masked).unwrap_or_else(|e| String::from_utf8_lossy(&e.into_bytes()).into_owned());
    (comments, masked_str)
}

fn collect_idents_in_str(src: &str) -> HashMap<String, usize> {
    let bytes = src.as_bytes();
    let n = bytes.len();
    let mut map: HashMap<String, usize> = HashMap::new();
    let mut i = 0;
    while i < n {
        let b = bytes[i];
        if b.is_ascii_alphabetic() || b == b'_' {
            let start = i;
            i += 1;
            while i < n && is_ident_char(bytes[i]) {
                i += 1;
            }
            if let Some(id) = src.get(start..i) {
                *map.entry(id.to_string()).or_insert(0) += 1;
            }
        } else {
            i += 1;
        }
    }
    map
}

// Manifest & lockfile parsing for `calibrate`

fn norm_pkg_name(raw: &str) -> String {
    raw.trim().to_ascii_lowercase().replace('_', "-")
}

fn unquote_toml_str(raw: &str) -> String {
    let s = raw.trim();
    if s.len() >= 2 && ((s.starts_with('"') && s.ends_with('"')) || (s.starts_with('\'') && s.ends_with('\''))) {
        return s[1..s.len() - 1].to_string();
    }
    s.to_string()
}

fn strip_toml_inline_comment(line: &str) -> &str {
    let bytes = line.as_bytes();
    let mut in_dq = false;
    let mut in_sq = false;
    let mut i = 0;
    while i < bytes.len() {
        let b = bytes[i];
        if in_dq {
            if b == b'\\' && i + 1 < bytes.len() {
                i += 2;
                continue;
            }
            if b == b'"' {
                in_dq = false;
            }
        } else if in_sq {
            if b == b'\'' {
                in_sq = false;
            }
        } else if b == b'"' {
            in_dq = true;
        } else if b == b'\'' {
            in_sq = true;
        } else if b == b'#' {
            return &line[..i];
        }
        i += 1;
    }
    line
}

fn parse_toml_sections(text: &str) -> HashMap<String, Vec<(String, String)>> {
    let mut map: HashMap<String, Vec<(String, String)>> = HashMap::new();
    let mut cur_section = String::new();
    let lines: Vec<&str> = text.lines().collect();
    let mut idx = 0;
    while idx < lines.len() {
        let raw = strip_toml_inline_comment(lines[idx]).trim();
        if raw.is_empty() {
            idx += 1;
            continue;
        }
        if raw.starts_with("[[") && raw.ends_with("]]") {
            cur_section = raw[2..raw.len() - 2].trim().to_string();
            idx += 1;
            continue;
        }
        if raw.starts_with('[') && raw.ends_with(']') {
            cur_section = raw[1..raw.len() - 1].trim().to_string();
            idx += 1;
            continue;
        }
        if let Some(eq) = raw.find('=') {
            let key = unquote_toml_str(raw[..eq].trim());
            let mut val = raw[eq + 1..].trim().to_string();
            if val.starts_with('[') && !val.contains(']') {
                let mut depth = val.matches('[').count() as isize - val.matches(']').count() as isize;
                while depth > 0 && idx + 1 < lines.len() {
                    idx += 1;
                    let cont = strip_toml_inline_comment(lines[idx]).trim();
                    depth += cont.matches('[').count() as isize - cont.matches(']').count() as isize;
                    val.push(' ');
                    val.push_str(cont);
                }
            } else if val.starts_with('{') && !val.contains('}') {
                let mut depth = val.matches('{').count() as isize - val.matches('}').count() as isize;
                while depth > 0 && idx + 1 < lines.len() {
                    idx += 1;
                    let cont = strip_toml_inline_comment(lines[idx]).trim();
                    depth += cont.matches('{').count() as isize - cont.matches('}').count() as isize;
                    val.push(' ');
                    val.push_str(cont);
                }
            }
            map.entry(cur_section.clone()).or_default().push((key, val));
        }
        idx += 1;
    }
    map
}

fn extract_toml_inline_field(val: &str, field: &str) -> Option<String> {
    let s = val.trim();
    if !s.starts_with('{') {
        return None;
    }
    let inner = s.trim_start_matches('{').trim_end_matches('}');
    for part in inner.split(',') {
        if let Some(eq) = part.find('=') {
            if unquote_toml_str(part[..eq].trim()) == field {
                return Some(unquote_toml_str(part[eq + 1..].trim()));
            }
        }
    }
    None
}

fn parse_toml_str_array(val: &str) -> Vec<String> {
    let s = val.trim();
    if !s.starts_with('[') {
        return Vec::new();
    }
    let mut out = Vec::new();
    let bytes = s.as_bytes();
    let mut i = 1;
    while i < bytes.len() {
        let b = bytes[i];
        if b == b'"' || b == b'\'' {
            let q = b;
            i += 1;
            let start = i;
            while i < bytes.len() && bytes[i] != q {
                if bytes[i] == b'\\' && i + 1 < bytes.len() {
                    i += 2;
                } else {
                    i += 1;
                }
            }
            if let Some(item) = s.get(start..i) {
                out.push(item.to_string());
            }
            i += 1;
        } else {
            i += 1;
        }
    }
    out
}

fn scan_toml_lock_versions(lock_path: &Path) -> HashMap<String, String> {
    let Ok(raw) = fs::read_to_string(lock_path) else {
        return HashMap::new();
    };
    let mut locked = HashMap::new();
    let mut in_pkg = false;
    let mut cur_name: Option<String> = None;
    let mut cur_ver: Option<String> = None;
    for line in raw.lines() {
        let s = line.trim();
        if s == "[[package]]" {
            if let (Some(n), Some(v)) = (cur_name.take(), cur_ver.take()) {
                locked.entry(norm_pkg_name(&n)).or_insert(v);
            }
            in_pkg = true;
            continue;
        }
        if s.starts_with('[') {
            if let (Some(n), Some(v)) = (cur_name.take(), cur_ver.take()) {
                locked.entry(norm_pkg_name(&n)).or_insert(v);
            }
            in_pkg = false;
            continue;
        }
        if in_pkg {
            if let Some(rest) = s.strip_prefix("name") {
                if let Some(eq) = rest.trim_start().strip_prefix('=') {
                    cur_name = Some(unquote_toml_str(eq));
                }
            } else if let Some(rest) = s.strip_prefix("version") {
                if let Some(eq) = rest.trim_start().strip_prefix('=') {
                    cur_ver = Some(unquote_toml_str(eq));
                }
            }
        }
    }
    if let (Some(n), Some(v)) = (cur_name, cur_ver) {
        locked.entry(norm_pkg_name(&n)).or_insert(v);
    }
    locked
}

fn parse_pep508_entries(entries: &[String]) -> Vec<(String, String)> {
    let mut out = Vec::new();
    for item in entries {
        let s = item.trim();
        if s.is_empty() {
            continue;
        }
        let end = s
            .find(|c: char| !(c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-')))
            .unwrap_or(s.len());
        if end == 0 {
            continue;
        }
        let name = norm_pkg_name(&s[..end]);
        let rest = s[end..].split(';').next().unwrap_or("").trim();
        out.push((name, if rest.is_empty() { "*".to_string() } else { rest.to_string() }));
    }
    out
}

fn cap_deps_json(declared: &[(String, String)], locked: &HashMap<String, String>) -> JsonVal {
    let mut out = Vec::new();
    let mut seen = HashSet::new();
    for (k, spec) in declared {
        if out.len() >= MAX_DEPS {
            break;
        }
        if !seen.insert(k.clone()) {
            continue;
        }
        let resolved = locked
            .get(&norm_pkg_name(k))
            .or_else(|| locked.get(k))
            .cloned()
            .unwrap_or_else(|| spec.clone());
        out.push((k.clone(), JsonVal::Str(resolved)));
    }
    JsonVal::Obj(out)
}

fn find_manifest_dir(search_dirs: &[PathBuf], files: &[&str]) -> Option<PathBuf> {
    for d in search_dirs {
        if files.iter().any(|f| d.join(f).is_file()) {
            return Some(d.clone());
        }
    }
    None
}

fn collect_search_dirs(root: &Path) -> Vec<PathBuf> {
    let mut lvl1 = Vec::new();
    if let Ok(rd) = fs::read_dir(root) {
        for ent in rd.flatten() {
            let p = ent.path();
            if p.is_dir() {
                let nm = ent.file_name();
                let s = nm.to_string_lossy();
                if !s.starts_with('.') && !SKIP_DIRS.contains(&s.as_ref()) {
                    lvl1.push(p);
                }
            }
        }
    }
    lvl1.sort();
    let mut lvl2 = Vec::new();
    for d1 in &lvl1 {
        if let Ok(rd) = fs::read_dir(d1) {
            let mut sub = Vec::new();
            for ent in rd.flatten() {
                let p = ent.path();
                if p.is_dir() {
                    let nm = ent.file_name();
                    let s = nm.to_string_lossy();
                    if !s.starts_with('.') && !SKIP_DIRS.contains(&s.as_ref()) {
                        sub.push(p);
                    }
                }
            }
            sub.sort();
            lvl2.extend(sub);
        }
    }
    let mut out = vec![root.to_path_buf()];
    out.extend(lvl1);
    out.extend(lvl2);
    out
}

fn extract_manifests(root: &Path) -> JsonVal {
    let search_dirs = collect_search_dirs(root);
    let mut manifests = Vec::new();

    // Python: pyproject.toml + .python-version + uv.lock/poetry.lock
    let py_dir = find_manifest_dir(&search_dirs, &["pyproject.toml"])
        .or_else(|| if root.join(".python-version").is_file() { Some(root.to_path_buf()) } else { None });
    if let Some(pd) = py_dir {
        let mut py_obj = Vec::new();
        if pd != root {
            if let Ok(rel) = pd.strip_prefix(root) {
                py_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
            }
        }
        let py_ver_file = if pd.join(".python-version").is_file() {
            pd.join(".python-version")
        } else {
            root.join(".python-version")
        };
        if let Ok(txt) = fs::read_to_string(&py_ver_file) {
            if let Some(pin) = txt.lines().map(str::trim).find(|l| !l.is_empty() && !l.starts_with('#')) {
                py_obj.push(("python_version_pin".to_string(), JsonVal::Str(pin.to_string())));
            }
        }
        let pyproj = pd.join("pyproject.toml");
        if let Ok(raw) = fs::read_to_string(&pyproj) {
            let secs = parse_toml_sections(&raw);
            let mut declared = Vec::new();
            let mut req_py: Option<String> = None;
            if let Some(proj) = secs.get("project") {
                for (k, v) in proj {
                    if k == "requires-python" {
                        req_py = Some(unquote_toml_str(v));
                    } else if k == "dependencies" {
                        declared.extend(parse_pep508_entries(&parse_toml_str_array(v)));
                    }
                }
            }
            if let Some(rp) = req_py.clone() {
                py_obj.push(("requires_python".to_string(), JsonVal::Str(rp)));
            }
            if let Some(ruff) = secs.get("tool.ruff") {
                for (k, v) in ruff {
                    if k == "target-version" {
                        py_obj.push(("ruff_target".to_string(), JsonVal::Str(unquote_toml_str(v))));
                    }
                }
            }
            if let Some(mypy) = secs.get("tool.mypy") {
                for (k, v) in mypy {
                    if k == "python_version" {
                        py_obj.push(("mypy_python".to_string(), JsonVal::Str(unquote_toml_str(v))));
                    }
                }
            }
            for (sec, kvs) in &secs {
                if sec == "project.optional-dependencies" || sec == "dependency-groups" {
                    for (_, v) in kvs {
                        declared.extend(parse_pep508_entries(&parse_toml_str_array(v)));
                    }
                } else if sec == "tool.poetry.dependencies" {
                    for (k, v) in kvs {
                        if k == "python" {
                            if req_py.is_none() {
                                py_obj.push(("requires_python".to_string(), JsonVal::Str(unquote_toml_str(v))));
                            }
                        } else {
                            let ver = extract_toml_inline_field(v, "version").unwrap_or_else(|| unquote_toml_str(v));
                            declared.push((norm_pkg_name(k), ver));
                        }
                    }
                }
            }
            let mut locked = HashMap::new();
            for ldir in [&pd, &root.to_path_buf()] {
                let mut found_lock = false;
                for lf in ["uv.lock", "poetry.lock"] {
                    let lp = ldir.join(lf);
                    if lp.is_file() {
                        py_obj.push(("lockfile".to_string(), JsonVal::Str(lf.to_string())));
                        locked = scan_toml_lock_versions(&lp);
                        found_lock = true;
                        break;
                    }
                }
                if found_lock {
                    break;
                }
            }
            if !declared.is_empty() {
                py_obj.push(("dependencies".to_string(), cap_deps_json(&declared, &locked)));
            }
        }
        if !py_obj.is_empty() {
            manifests.push(("python".to_string(), JsonVal::Obj(py_obj)));
        }
    }

    // Pixi / Mojo
    if let Some(px_dir) = find_manifest_dir(&search_dirs, &["pixi.toml", "mojoproject.toml"]) {
        let mname = if px_dir.join("pixi.toml").is_file() { "pixi.toml" } else { "mojoproject.toml" };
        let mut px_obj = vec![("manifest".to_string(), JsonVal::Str(mname.to_string()))];
        if px_dir != root {
            if let Ok(rel) = px_dir.strip_prefix(root) {
                px_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
            }
        }
        if let Ok(raw) = fs::read_to_string(px_dir.join(mname)) {
            let secs = parse_toml_sections(&raw);
            for wsec in ["workspace", "project"] {
                if let Some(kvs) = secs.get(wsec) {
                    for (k, v) in kvs {
                        if k == "channels" {
                            let chs: Vec<JsonVal> = parse_toml_str_array(v).into_iter().map(JsonVal::Str).collect();
                            px_obj.push(("channels".to_string(), JsonVal::Arr(chs)));
                        }
                    }
                }
            }
            let mut declared = Vec::new();
            if let Some(kvs) = secs.get("dependencies") {
                for (k, v) in kvs {
                    let ver = extract_toml_inline_field(v, "version").unwrap_or_else(|| unquote_toml_str(v));
                    declared.push((k.clone(), ver));
                }
            }
            let px_lock = if px_dir.join("pixi.lock").is_file() { px_dir.join("pixi.lock") } else { root.join("pixi.lock") };
            let locked = HashMap::new();
            if px_lock.is_file() {
                px_obj.push(("lockfile".to_string(), JsonVal::Str("pixi.lock".to_string())));
            }
            if !declared.is_empty() {
                px_obj.push(("dependencies".to_string(), cap_deps_json(&declared, &locked)));
            }
        }
        manifests.push(("pixi_mojo".to_string(), JsonVal::Obj(px_obj)));
    }

    // Rust: Cargo.toml + rust-toolchain.toml + Cargo.lock
    if let Some(rs_dir) = find_manifest_dir(&search_dirs, &["Cargo.toml"]) {
        let mut rs_obj = Vec::new();
        if rs_dir != root {
            if let Ok(rel) = rs_dir.strip_prefix(root) {
                rs_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
            }
        }
        let mut declared = Vec::new();
        if let Ok(raw) = fs::read_to_string(rs_dir.join("Cargo.toml")) {
            let secs = parse_toml_sections(&raw);
            let mut edition: Option<String> = None;
            let mut msrv: Option<String> = None;
            for sec_name in ["package", "workspace.package"] {
                if let Some(kvs) = secs.get(sec_name) {
                    for (k, v) in kvs {
                        if k == "edition" && edition.is_none() {
                            edition = Some(unquote_toml_str(v));
                        } else if k == "rust-version" && msrv.is_none() {
                            msrv = Some(unquote_toml_str(v));
                        }
                    }
                }
            }
            if let Some(ed) = edition {
                rs_obj.push(("edition".to_string(), JsonVal::Str(ed)));
            }
            if let Some(rv) = msrv {
                rs_obj.push(("rust_version".to_string(), JsonVal::Str(rv)));
            }
            for dep_sec in ["dependencies", "workspace.dependencies"] {
                if let Some(kvs) = secs.get(dep_sec) {
                    for (k, v) in kvs {
                        if v.trim().starts_with('{') {
                            let ver = extract_toml_inline_field(v, "version")
                                .or_else(|| extract_toml_inline_field(v, "git"))
                                .unwrap_or_else(|| "workspace".to_string());
                            let pkg_key = extract_toml_inline_field(v, "package");
                            let spec = if let Some(pk) = pkg_key {
                                if pk != *k { format!("{pk}@{ver}") } else { ver }
                            } else {
                                ver
                            };
                            declared.push((k.clone(), spec));
                        } else {
                            declared.push((k.clone(), unquote_toml_str(v)));
                        }
                    }
                }
            }
        }
        let rt_file = if rs_dir.join("rust-toolchain.toml").is_file() {
            rs_dir.join("rust-toolchain.toml")
        } else {
            root.join("rust-toolchain.toml")
        };
        if let Ok(rt_raw) = fs::read_to_string(&rt_file) {
            let rsecs = parse_toml_sections(&rt_raw);
            if let Some(tc) = rsecs.get("toolchain") {
                for (k, v) in tc {
                    if k == "channel" {
                        rs_obj.push(("toolchain_channel".to_string(), JsonVal::Str(unquote_toml_str(v))));
                    }
                }
            }
        }
        let clock = if rs_dir.join("Cargo.lock").is_file() { rs_dir.join("Cargo.lock") } else { root.join("Cargo.lock") };
        let locked = if clock.is_file() {
            rs_obj.push(("lockfile".to_string(), JsonVal::Str("Cargo.lock".to_string())));
            scan_toml_lock_versions(&clock)
        } else {
            HashMap::new()
        };
        if !declared.is_empty() {
            rs_obj.push(("dependencies".to_string(), cap_deps_json(&declared, &locked)));
        }
        manifests.push(("rust".to_string(), JsonVal::Obj(rs_obj)));
    }

    // JS / TS: package.json + tsconfig.json + lockfiles
    let js_dir = find_manifest_dir(&search_dirs, &["package.json"])
        .or_else(|| find_manifest_dir(&search_dirs, &["tsconfig.json"]));
    if let Some(jd) = js_dir {
        let mut js_obj = Vec::new();
        if jd != root {
            if let Ok(rel) = jd.strip_prefix(root) {
                js_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
            }
        }
        let mut declared = Vec::new();
        if let Ok(raw) = fs::read_to_string(jd.join("package.json")) {
            if let Some(pj) = JsonParser::parse(&raw) {
                for key in ["type", "packageManager", "engines"] {
                    if let Some(v) = pj.get(key) {
                        js_obj.push((key.to_string(), v.clone()));
                    }
                }
                for sec in ["dependencies", "devDependencies"] {
                    if let Some(entries) = pj.get(sec).and_then(JsonVal::as_obj) {
                        for (k, v) in entries {
                            if let Some(sv) = v.as_str() {
                                declared.push((k.clone(), sv.to_string()));
                            }
                        }
                    }
                }
            }
        }
        let mut locked = HashMap::new();
        for ldir in [&jd, &root.to_path_buf()] {
            let mut found = false;
            for lf in ["pnpm-lock.yaml", "bun.lock", "bun.lockb", "package-lock.json", "yarn.lock"] {
                let lp = ldir.join(lf);
                if lp.is_file() {
                    js_obj.push(("lockfile".to_string(), JsonVal::Str(lf.to_string())));
                    if lf == "package-lock.json" || lf == "bun.lock" {
                        if let Ok(lraw) = fs::read_to_string(&lp) {
                            if let Some(pl) = JsonParser::parse(&strip_jsonc(&lraw)) {
                                if let Some(pkgs) = pl.get("packages").and_then(JsonVal::as_obj) {
                                    for (pk, pv) in pkgs {
                                        if let Some(stripped) = pk.strip_prefix("node_modules/") {
                                            if let Some(ver) = pv.get("version").and_then(JsonVal::as_str) {
                                                locked.insert(stripped.to_string(), ver.to_string());
                                            }
                                        } else if let Some(arr) = pv.as_arr() {
                                            if let Some(first) = arr.first().and_then(JsonVal::as_str) {
                                                if let Some((_, ver)) = first.rsplit_once('@') {
                                                    locked.insert(pk.clone(), ver.to_string());
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                    found = true;
                    break;
                }
            }
            if found {
                break;
            }
        }
        if !declared.is_empty() {
            js_obj.push(("dependencies".to_string(), cap_deps_json(&declared, &locked)));
        }
        let tsconfig = if jd.join("tsconfig.json").is_file() { jd.join("tsconfig.json") } else { root.join("tsconfig.json") };
        if let Ok(ts_raw) = fs::read_to_string(&tsconfig) {
            if let Some(ts) = JsonParser::parse(&strip_jsonc(&ts_raw)) {
                if let Some(co) = ts.get("compilerOptions") {
                    let mut kept = Vec::new();
                    for k in ["target", "module", "moduleResolution", "strict", "jsx"] {
                        if let Some(v) = co.get(k) {
                            kept.push((k.to_string(), v.clone()));
                        }
                    }
                    if !kept.is_empty() {
                        js_obj.push(("tsconfig".to_string(), JsonVal::Obj(kept)));
                    }
                }
            }
        }
        if !js_obj.is_empty() {
            manifests.push(("js_ts".to_string(), JsonVal::Obj(js_obj)));
        }
    }

    // Go: go.mod
    if let Some(go_dir) = find_manifest_dir(&search_dirs, &["go.mod"]) {
        if let Ok(gm) = fs::read_to_string(go_dir.join("go.mod")) {
            let mut go_obj = Vec::new();
            if go_dir != root {
                if let Ok(rel) = go_dir.strip_prefix(root) {
                    go_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
                }
            }
            let mut deps = Vec::new();
            for line in gm.lines() {
                let s = line.trim();
                if s.is_empty() || s.starts_with("//") {
                    continue;
                }
                if let Some(ver) = s.strip_prefix("go ") {
                    go_obj.push(("go_version".to_string(), JsonVal::Str(ver.trim().to_string())));
                    continue;
                }
                if let Some(tc) = s.strip_prefix("toolchain ") {
                    go_obj.push(("toolchain".to_string(), JsonVal::Str(tc.trim().to_string())));
                    continue;
                }
                if s.contains("// indirect") {
                    continue;
                }
                let clean = s.strip_prefix("require ").unwrap_or(s).trim();
                let mut parts = clean.split_whitespace();
                if let (Some(mod_p), Some(ver)) = (parts.next(), parts.next()) {
                    if mod_p.contains('.') && ver.starts_with('v') && deps.len() < MAX_DEPS {
                        deps.push((mod_p.to_string(), JsonVal::Str(ver.to_string())));
                    }
                }
            }
            if !deps.is_empty() {
                go_obj.push(("dependencies".to_string(), JsonVal::Obj(deps)));
            }
            if !go_obj.is_empty() {
                manifests.push(("go".to_string(), JsonVal::Obj(go_obj)));
            }
        }
    }

    // C/C++ CMakeLists.txt & Zig build.zig.zon
    if let Some(cm_dir) = find_manifest_dir(&search_dirs, &["CMakeLists.txt"]) {
        if let Ok(cm) = fs::read_to_string(cm_dir.join("CMakeLists.txt")) {
            let mut cpp_obj = Vec::new();
            if cm_dir != root {
                if let Ok(rel) = cm_dir.strip_prefix(root) {
                    cpp_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
                }
            }
            for pat in ["CMAKE_CXX_STANDARD", "cxx_std_"] {
                if let Some(pos) = cm.find(pat) {
                    let rest = cm[pos + pat.len()..].trim_start();
                    let digits: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
                    if !digits.is_empty() {
                        cpp_obj.push(("cxx_standard".to_string(), JsonVal::Str(digits)));
                        break;
                    }
                }
            }
            if !cpp_obj.is_empty() {
                manifests.push(("cpp".to_string(), JsonVal::Obj(cpp_obj)));
            }
        }
    }

    if let Some(zig_dir) = find_manifest_dir(&search_dirs, &["build.zig.zon"]) {
        if let Ok(zz) = fs::read_to_string(zig_dir.join("build.zig.zon")) {
            if let Some(pos) = zz.find(".minimum_zig_version") {
                if let Some(q1) = zz[pos..].find('"') {
                    let start = pos + q1 + 1;
                    if let Some(q2) = zz[start..].find('"') {
                        let mut zig_obj = Vec::new();
                        if zig_dir != root {
                            if let Ok(rel) = zig_dir.strip_prefix(root) {
                                zig_obj.push(("subpath".to_string(), JsonVal::Str(rel.to_string_lossy().replace('\\', "/"))));
                            }
                        }
                        zig_obj.push(("minimum_zig_version".to_string(), JsonVal::Str(zz[start..start + q2].to_string())));
                        manifests.push(("zig".to_string(), JsonVal::Obj(zig_obj)));
                    }
                }
            }
        }
    }

    JsonVal::Obj(manifests)
}

// Polyglot symbol, function span, and craft analysis

struct BraceFn {
    name: String,
    span: usize,
    start_line: usize,
    end_line: usize,
    is_indented: bool,
    mods: String,
}

fn scan_brace_fns(lines: &[&str]) -> Vec<BraceFn> {
    let mut fns = Vec::new();
    let n = lines.len();
    let mut i = 0;
    while i < n {
        let ln = lines[i];
        let trimmed = ln.trim_start();
        let indent = ln.len() - trimmed.len();
        let mut parsed: Option<(String, String, bool)> = None;

        // Check `fn|func|function` declarations.
        if let Some((mods, name)) = match_brace_fn_header(trimmed) {
            parsed = Some((name, mods, false));
        } else if let Some((mods, name)) = match_js_arrow_header(trimmed) {
            parsed = Some((name, mods, true));
        }

        let Some((name, mods, is_arrow)) = parsed else {
            i += 1;
            continue;
        };

        if !is_arrow {
            let mut depth: isize = 0;
            let mut paren_depth: isize = 0;
            let mut opened = false;
            let mut end = i;
            let limit = n.min(i + 500);
            for (j, cur) in lines.iter().enumerate().take(limit).skip(i) {
                for b in cur.bytes() {
                    match b {
                        b'(' => paren_depth += 1,
                        b')' => paren_depth -= 1,
                        b'{' => {
                            if paren_depth <= 0 {
                                opened = true;
                            }
                            depth += 1;
                        }
                        b'}' => depth -= 1,
                        _ => {}
                    }
                }
                end = j;
                if opened && depth <= 0 {
                    if j == i && cur.trim_end().ends_with(';') {
                        let after_paren = cur.rfind(')').map(|p| &cur[p + 1..]).unwrap_or("");
                        if !after_paren.contains('}') {
                            opened = false;
                        }
                    }
                    break;
                }
                if !opened && paren_depth <= 0 && cur.trim_end().ends_with(';') {
                    break;
                }
            }
            if opened {
                fns.push(BraceFn {
                    name,
                    span: end - i + 1,
                    start_line: i + 1,
                    end_line: end + 1,
                    is_indented: indent > 0,
                    mods,
                });
            }
            i = end + 1;
        } else {
            // Arrow function
            let arrow_pos = ln.find("=>").unwrap_or(ln.len());
            let rhs = ln[arrow_pos + 2..].trim_start();
            let mut end = i;
            if rhs.starts_with('{') {
                let mut bdepth: isize = 0;
                let limit = n.min(i + 150);
                for (j, cur) in lines.iter().enumerate().take(limit).skip(i) {
                    let seg = if j == i { rhs } else { cur };
                    for b in seg.bytes() {
                        if b == b'{' {
                            bdepth += 1;
                        } else if b == b'}' {
                            bdepth -= 1;
                        }
                    }
                    end = j;
                    if bdepth <= 0 {
                        break;
                    }
                }
            } else {
                let mut pdepth: isize = 0;
                for b in rhs.bytes() {
                    if b == b'(' { pdepth += 1; } else if b == b')' { pdepth -= 1; }
                }
                let limit = n.min(i + 20);
                for j in i..limit {
                    if j > i {
                        for b in lines[j].bytes() {
                            if b == b'(' { pdepth += 1; } else if b == b')' { pdepth -= 1; }
                        }
                    }
                    end = j;
                    let cur_s = if j == i { rhs } else { lines[j].trim() };
                    let next_stops = j + 1 >= n
                        || lines[j + 1].trim().is_empty()
                        || !lines[j + 1].as_bytes().first().is_some_and(|b| b.is_ascii_whitespace());
                    if !cur_s.is_empty() && pdepth <= 0 && (cur_s.ends_with(';') || next_stops) {
                        break;
                    }
                }
            }
            fns.push(BraceFn {
                name,
                span: end - i + 1,
                start_line: i + 1,
                end_line: end + 1,
                is_indented: indent > 0,
                mods,
            });
            i = end + 1;
        }
    }
    fns
}

fn match_brace_fn_header(trimmed: &str) -> Option<(String, String)> {
    let mut rest = trimmed;
    let mut mods = String::new();
    loop {
        let mut matched_mod = false;
        for kw in ["pub", "export", "default", "async", "unsafe", "const", "extern", "static", "inline"] {
            if let Some(after) = rest.strip_prefix(kw) {
                if after.starts_with(char::is_whitespace) || (kw == "pub" && after.starts_with('(')) {
                    let mut take = kw.len();
                    if kw == "pub" && after.starts_with('(') {
                        if let Some(close) = after.find(')') {
                            take += close + 1;
                        }
                    } else if kw == "extern" {
                        let rem = after.trim_start();
                        if rem.starts_with('"') {
                            if let Some(q2) = rem[1..].find('"') {
                                take = (rest.len() - rem.len()) + 1 + q2 + 1;
                            }
                        }
                    }
                    mods.push_str(&rest[..take]);
                    mods.push(' ');
                    rest = rest[take..].trim_start();
                    matched_mod = true;
                    break;
                }
            }
        }
        if !matched_mod {
            break;
        }
    }
    for kw in ["fn", "func", "function"] {
        if let Some(after) = rest.strip_prefix(kw) {
            let mut after = after;
            if kw == "function" && after.trim_start().starts_with('*') {
                after = after.trim_start()[1..].trim_start();
            } else if after.starts_with(char::is_whitespace) {
                after = after.trim_start();
            } else {
                continue;
            }
            let name: String = after.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if !name.is_empty() {
                return Some((mods, name));
            }
        }
    }
    None
}

fn match_js_arrow_header(trimmed: &str) -> Option<(String, String)> {
    let mut mods = String::new();
    let mut rest = trimmed;
    if let Some(after) = rest.strip_prefix("export") {
        if after.starts_with(char::is_whitespace) {
            mods.push_str("export ");
            rest = after.trim_start();
        }
    }
    let after_decl = if let Some(a) = rest.strip_prefix("const") {
        a
    } else if let Some(a) = rest.strip_prefix("let") {
        a
    } else {
        return None;
    };
    if !after_decl.starts_with(char::is_whitespace) {
        return None;
    }
    let after_decl = after_decl.trim_start();
    let name: String = after_decl.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
    if name.is_empty() {
        return None;
    }
    let after_name = &after_decl[name.len()..];
    let eq_pos = after_name.find('=')?;
    let rhs = after_name[eq_pos + 1..].trim_start();
    if after_name[..eq_pos].contains('(') || after_name[..eq_pos].contains('{') {
        return None;
    }
    if after_name.as_bytes().get(eq_pos + 1) == Some(&b'>') {
        return None;
    }
    let rhs_no_async = rhs
        .strip_prefix("async")
        .filter(|s| s.starts_with(char::is_whitespace) || s.starts_with('('))
        .map(str::trim_start)
        .unwrap_or(rhs);
    if !rhs_no_async.starts_with('(') {
        return None;
    }
    let mut pdepth = 0isize;
    let mut close_idx = None;
    for (idx, b) in rhs_no_async.bytes().enumerate() {
        if b == b'(' {
            pdepth += 1;
        } else if b == b')' {
            pdepth -= 1;
            if pdepth == 0 {
                close_idx = Some(idx);
                break;
            }
        }
    }
    let ci = close_idx?;
    let tail = rhs_no_async[ci + 1..].trim_start();
    if tail.starts_with("=>") || (tail.starts_with(':') && tail.contains("=>")) {
        return Some((mods, name));
    }
    None
}

struct PyFuncInfo {
    name: String,
    start_line: usize,
    end_line: usize,
    top_level: bool,
    has_decorator: bool,
    doc_lines: usize,
    has_template_doc: bool,
    is_stub: bool,
}

struct PyClassInfo {
    name: String,
    line: usize,
    bases: Vec<String>,
    metaclass_abc: bool,
}

struct PyExceptInfo {
    start_line: usize,
    end_line: usize,
    is_broad: bool,
    body_lines: Vec<String>,
}

struct PyParsed {
    funcs: Vec<PyFuncInfo>,
    classes: Vec<PyClassInfo>,
    excepts: Vec<PyExceptInfo>,
    exported: HashSet<String>,
    raise_count: usize,
    assert_count: usize,
    narrow_except_count: usize,
    broad_except_count: usize,
    custom_exc_count: usize,
}

fn is_template_doc(doc: &str) -> bool {
    if doc.contains(":param ") {
        return true;
    }
    for ln in doc.lines() {
        let t = ln.trim();
        if matches!(t, "Args:" | "Arguments:" | "Parameters:" | "Returns:" | "Yields:" | "Raises:") {
            return true;
        }
    }
    false
}

fn parse_python_module(raw_text: &str, masked: &str) -> PyParsed {
    let raw_lines: Vec<&str> = raw_text.lines().collect();
    let mask_lines: Vec<&str> = masked.lines().collect();
    let n = raw_lines.len();
    let mut parsed = PyParsed {
        funcs: Vec::new(),
        classes: Vec::new(),
        excepts: Vec::new(),
        exported: HashSet::new(),
        raise_count: 0,
        assert_count: 0,
        narrow_except_count: 0,
        broad_except_count: 0,
        custom_exc_count: 0,
    };

    // Collect __all__ entries when present.
    if let Some(pos) = raw_text.find("__all__") {
        let tail = &raw_text[pos + 7..];
        if let Some(eq) = tail.trim_start().strip_prefix('=') {
            let eq = eq.trim_start();
            if eq.starts_with('[') || eq.starts_with('(') {
                let close = if eq.starts_with('[') { ']' } else { ')' };
                if let Some(end) = eq.find(close) {
                    let mut in_q = None;
                    let mut start = 0;
                    for (idx, ch) in eq[..end].char_indices() {
                        if let Some(q) = in_q {
                            if ch == q {
                                parsed.exported.insert(eq[start..idx].to_string());
                                in_q = None;
                            }
                        } else if ch == '"' || ch == '\'' {
                            in_q = Some(ch);
                            start = idx + 1;
                        }
                    }
                }
            }
        }
    }

    let mut i = 0;
    while i < n {
        let ml = mask_lines.get(i).copied().unwrap_or("");
        let trim_m = ml.trim();
        if trim_m.is_empty() {
            i += 1;
            continue;
        }
        let indent = ml.len() - ml.trim_start().len();

        if trim_m.starts_with("raise ") || trim_m == "raise" {
            parsed.raise_count += 1;
        } else if trim_m.starts_with("assert ") || trim_m.starts_with("assert(") {
            parsed.assert_count += 1;
        }

        // Parse class declaration
        if let Some(after_cls) = trim_m.strip_prefix("class ") {
            let cname: String = after_cls.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if !cname.is_empty() {
                let mut header = raw_lines[i].to_string();
                let mut k = i;
                while !header.contains(':') && k + 1 < n {
                    k += 1;
                    header.push(' ');
                    header.push_str(raw_lines[k].trim());
                }
                let mut bases = Vec::new();
                let mut metaclass_abc = false;
                if let Some(lp) = header.find('(') {
                    if let Some(rp) = header.rfind(')') {
                        if rp > lp {
                            for part in header[lp + 1..rp].split(',') {
                                let p = part.trim();
                                if let Some((kw, val)) = p.split_once('=') {
                                    if kw.trim() == "metaclass" && val.trim().ends_with("ABCMeta") {
                                        metaclass_abc = true;
                                    }
                                } else if !p.is_empty() {
                                    let bname = p.rsplit('.').next().unwrap_or(p).split('[').next().unwrap_or(p).trim();
                                    if !bname.is_empty() {
                                        if bname.ends_with("Error") || bname.ends_with("Exception") {
                                            parsed.custom_exc_count += 1;
                                        }
                                        bases.push(bname.to_string());
                                    }
                                }
                            }
                        }
                    }
                }
                parsed.classes.push(PyClassInfo { name: cname, line: i + 1, bases, metaclass_abc });
            }
        }

        // Parse def / async def
        let def_after = trim_m
            .strip_prefix("async ")
            .map(str::trim_start)
            .unwrap_or(trim_m)
            .strip_prefix("def ");
        if let Some(after_def) = def_after {
            let fname: String = after_def.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if !fname.is_empty() {
                let has_decorator = i > 0 && raw_lines[i - 1].trim_start().starts_with('@');
                let mut sig_end = i;
                let mut pdepth = 0isize;
                let mut seen_paren = false;
                while sig_end < n {
                    let line_m = mask_lines[sig_end];
                    for b in line_m.bytes() {
                        if b == b'(' { pdepth += 1; seen_paren = true; }
                        else if b == b')' { pdepth -= 1; }
                    }
                    if seen_paren && pdepth <= 0 && line_m.trim_end().ends_with(':') {
                        break;
                    }
                    sig_end += 1;
                }
                let mut end_line = sig_end;
                let mut first_stmt_line: Option<usize> = None;
                for j in (sig_end + 1)..n {
                    let jl = mask_lines[j];
                    let j_raw = raw_lines[j].trim();
                    if jl.trim().is_empty() {
                        if !j_raw.is_empty() {
                            if first_stmt_line.is_none() {
                                first_stmt_line = Some(j);
                            }
                            end_line = j;
                        }
                        continue;
                    }
                    let j_ind = jl.len() - jl.trim_start().len();
                    if j_ind <= indent {
                        break;
                    }
                    if first_stmt_line.is_none() {
                        first_stmt_line = Some(j);
                    }
                    end_line = j;
                }
                // Check docstring & stub ellipsis
                let mut doc_lines = 0usize;
                let mut has_template_doc = false;
                let mut is_stub = false;
                if let Some(fs_idx) = first_stmt_line {
                    let first_raw = raw_lines[fs_idx].trim();
                    if first_raw == "..." && fs_idx == end_line {
                        is_stub = true;
                    } else if first_raw.starts_with("\"\"\"") || first_raw.starts_with("'''") {
                        let q = &first_raw[..3];
                        let mut d_end = fs_idx;
                        let mut doc_buf = String::from(&first_raw[3..]);
                        if first_raw.len() >= 6 && first_raw[3..].contains(q) {
                            if let Some(close_pos) = doc_buf.find(q) {
                                doc_buf.truncate(close_pos);
                            }
                        } else {
                            for j in (fs_idx + 1)..=end_line {
                                d_end = j;
                                let rj = raw_lines[j];
                                if let Some(cp) = rj.find(q) {
                                    doc_buf.push('\n');
                                    doc_buf.push_str(&rj[..cp]);
                                    break;
                                }
                                doc_buf.push('\n');
                                doc_buf.push_str(rj);
                            }
                        }
                        doc_lines = d_end - fs_idx + 1;
                        has_template_doc = is_template_doc(&doc_buf);
                    }
                }
                parsed.funcs.push(PyFuncInfo {
                    name: fname,
                    start_line: i + 1,
                    end_line: end_line + 1,
                    top_level: indent == 0,
                    has_decorator,
                    doc_lines,
                    has_template_doc,
                    is_stub,
                });
            }
        }

        // Parse except handler
        if trim_m == "except:" || trim_m.starts_with("except ") || trim_m.starts_with("except(") {
            if let Some(colon) = trim_m.find(':') {
                let hdr = trim_m[6..colon].trim();
                let exc_part = hdr.split(" as ").next().unwrap_or(hdr).trim();
                let is_broad = exc_part.is_empty()
                    || exc_part.split(&['(', ')', ',', ' ', '*'][..]).any(|tok| {
                        let base = tok.rsplit('.').next().unwrap_or(tok);
                        base == "Exception" || base == "BaseException"
                    });
                if is_broad {
                    parsed.broad_except_count += 1;
                } else {
                    parsed.narrow_except_count += 1;
                }
                let mut end_line = i;
                let mut body_lines = Vec::new();
                let inline_body = trim_m[colon + 1..].trim();
                if !inline_body.is_empty() {
                    body_lines.push(inline_body.to_string());
                } else {
                    for j in (i + 1)..n {
                        let jl = mask_lines[j];
                        if jl.trim().is_empty() {
                            if raw_lines[j].trim() == "..." {
                                body_lines.push("...".to_string());
                                end_line = j;
                            }
                            continue;
                        }
                        let j_ind = jl.len() - jl.trim_start().len();
                        if j_ind <= indent {
                            break;
                        }
                        end_line = j;
                        body_lines.push(jl.trim().to_string());
                    }
                }
                parsed.excepts.push(PyExceptInfo {
                    start_line: i + 1,
                    end_line: end_line + 1,
                    is_broad,
                    body_lines,
                });
            }
        }

        i += 1;
    }

    parsed
}

fn py_handler_swallows(exc: &PyExceptInfo, raw_lines: &[&str]) -> bool {
    if !exc.is_broad {
        return false;
    }
    let s_idx = exc.start_line.saturating_sub(1);
    let e_idx = exc.end_line.min(raw_lines.len());
    for ln in &raw_lines[s_idx..e_idx] {
        if has_ignore_note(ln) {
            return false;
        }
    }
    if exc.body_lines.is_empty() {
        return true;
    }
    for stmt in &exc.body_lines {
        let s = stmt.trim();
        if s.is_empty() || matches!(s, "pass" | "continue" | "break" | "...") {
            continue;
        }
        if s.starts_with("raise") || s.contains("exit(") || s.contains("abort(") || s.contains("fail(") {
            return false;
        }
        if let Some(ret) = s.strip_prefix("return") {
            let rv = ret.trim();
            if rv.is_empty() || matches!(rv, "None" | "False" | "0" | "[]" | "{}" | "set()" | "\"\"" | "''") {
                continue;
            }
            return false;
        }
        let is_log = s.starts_with("print(")
            || s.starts_with("warnings.warn(")
            || ["logging.", "logger.", "log.", "LOG.", "LOGGER."]
                .iter()
                .any(|pfx| s.starts_with(pfx) || s.contains(&format!(".{pfx}")));
        if is_log {
            continue;
        }
        return false;
    }
    true
}

fn has_ignore_note(line: &str) -> bool {
    let low = line.to_ascii_lowercase();
    for marker in [
        "# ignore:",
        "// ignore:",
        "/* ignore:",
        "# best-effort:",
        "// best-effort:",
        "/* best-effort:",
    ] {
        if let Some(pos) = low.find(marker) {
            if !low[pos + marker.len()..].trim().is_empty() {
                return true;
            }
        }
    }
    false
}

fn record_symbol_naming(name: &str, is_type: bool, is_module: bool, counts: &mut BTreeMap<&'static str, usize>) {
    let low = name.to_ascii_lowercase();
    if is_module {
        if low == "util" || low == "utils" || low == "helper" || low == "helpers"
            || low.ends_with("_util") || low.ends_with("_utils") || low.ends_with("_helper") || low.ends_with("_helpers")
        {
            *counts.entry("util_helper_names").or_insert(0) += 1;
        }
        return;
    }
    if is_type && name.len() > 7 && name.ends_with("Manager") {
        *counts.entry("manager_suffix").or_insert(0) += 1;
    } else if is_type && name.len() > 12 && name.ends_with("Orchestrator") {
        *counts.entry("orchestrator_suffix").or_insert(0) += 1;
    } else if is_type && name.len() > 7 && name.ends_with("Service") {
        *counts.entry("service_suffix").or_insert(0) += 1;
    } else if is_type && name.len() > 7 && name.ends_with("Handler") {
        *counts.entry("handler_suffix").or_insert(0) += 1;
    }
    if matches!(low.as_str(), "process_data" | "processdata" | "handle_request" | "handlerequest") {
        *counts.entry("process_handle_verbs").or_insert(0) += 1;
    }
    if low == "util" || low == "utils" || low == "helper" || low == "helpers"
        || low.ends_with("_util") || low.ends_with("_utils") || low.ends_with("_helper") || low.ends_with("_helpers")
    {
        *counts.entry("util_helper_names").or_insert(0) += 1;
    }
}

fn classify_slop_symbol(name: &str, is_type: bool, is_module: bool) -> Option<&'static str> {
    let low = name.to_ascii_lowercase();
    if is_module {
        if matches!(low.as_str(), "util" | "utils" | "helper" | "helpers")
            || low.ends_with("_util") || low.ends_with("_utils") || low.ends_with("_helper") || low.ends_with("_helpers")
        {
            return Some("util_helper");
        }
        return None;
    }
    if matches!(low.as_str(), "process_data" | "processdata" | "handle_request" | "handlerequest") {
        return Some("process_handle");
    }
    if is_type && name.len() > 7 && name.ends_with("Manager") {
        return Some("manager");
    }
    if is_type && name.len() > 12 && name.ends_with("Orchestrator") {
        return Some("orchestrator");
    }
    if matches!(low.as_str(), "util" | "utils" | "helper" | "helpers")
        || low.ends_with("_util") || low.ends_with("_utils") || low.ends_with("_helper") || low.ends_with("_helpers")
        || (name.len() > 4 && (name.ends_with("Util") || name.ends_with("Utils") || name.ends_with("Helper") || name.ends_with("Helpers")))
    {
        return Some("util_helper");
    }
    None
}

fn extract_decl_symbols(masked: &str, ext: &str) -> Vec<(usize, String, bool)> {
    let mut out = Vec::new();
    for (idx, ln) in masked.lines().enumerate() {
        let lineno = idx + 1;
        let mut rest = ln.trim_start();
        if ext == "mojo" {
            let after = rest.strip_prefix("async ").map(str::trim_start).unwrap_or(rest);
            if let Some(a) = after.strip_prefix("def ").or_else(|| after.strip_prefix("fn ")) {
                let nm: String = a.trim_start().chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
                if !nm.is_empty() {
                    out.push((lineno, nm, false));
                }
            }
            continue;
        }
        if let Some((_, fn_name)) = match_brace_fn_header(rest) {
            out.push((lineno, fn_name, false));
            continue;
        }
        if JS_TS_EXTS.contains(&ext) {
            if let Some((_, arrow_name)) = match_js_arrow_header(rest) {
                out.push((lineno, arrow_name, false));
                continue;
            }
        }
        loop {
            let mut stripped = false;
            for kw in ["pub", "export", "default", "abstract"] {
                if let Some(after) = rest.strip_prefix(kw) {
                    if after.starts_with(char::is_whitespace) || (kw == "pub" && after.starts_with('(')) {
                        let mut skip = kw.len();
                        if kw == "pub" && after.starts_with('(') {
                            if let Some(c) = after.find(')') {
                                skip += c + 1;
                            }
                        }
                        rest = rest[skip..].trim_start();
                        stripped = true;
                        break;
                    }
                }
            }
            if !stripped {
                break;
            }
        }
        for kw in ["class ", "struct ", "interface ", "trait ", "enum ", "type "] {
            if let Some(after) = rest.strip_prefix(kw) {
                let nm: String = after.trim_start().chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
                if !nm.is_empty() {
                    out.push((lineno, nm, true));
                }
                break;
            }
        }
    }
    out
}

fn has_uniform_docstrings(raw_text: &str, masked: &str, ext: &str) -> (bool, usize, usize) {
    if ext == "py" {
        let py = parse_python_module(raw_text, masked);
        let fns: Vec<&PyFuncInfo> = py.funcs.iter().filter(|f| !f.is_stub).collect();
        let total = fns.len();
        if total < 5 {
            return (false, 0, total);
        }
        let tpl = fns.iter().filter(|f| f.has_template_doc).count();
        return ((tpl as f64 / total as f64) > 0.80, tpl, total);
    }
    if ext == "mojo" {
        let lines: Vec<&str> = raw_text.lines().collect();
        let mut total = 0usize;
        let mut tpl = 0usize;
        for (idx, ln) in lines.iter().enumerate() {
            let t = ln.trim_start().strip_prefix("async ").map(str::trim_start).unwrap_or(ln.trim_start());
            if t.starts_with("def ") || t.starts_with("fn ") {
                total += 1;
                let end = lines.len().min(idx + 25);
                let window = lines[idx + 1..end].join("\n");
                if (window.contains("\"\"\"") || window.contains("'''")) && is_template_doc(&window) {
                    tpl += 1;
                }
            }
        }
        return (total >= 5 && (tpl as f64 / total as f64) > 0.80, tpl, total);
    }
    if JS_TS_EXTS.contains(&ext) {
        let mlines: Vec<&str> = masked.lines().collect();
        let fns = scan_brace_fns(&mlines);
        let total = fns.len();
        if total < 5 {
            return (false, 0, total);
        }
        let mut tpl = 0usize;
        let mut pos = 0;
        while let Some(s) = raw_text[pos..].find("/**") {
            let abs_s = pos + s;
            if let Some(e) = raw_text[abs_s + 3..].find("*/") {
                let block = &raw_text[abs_s..abs_s + 3 + e + 2];
                if block.contains("@param") && block.contains("@return") {
                    tpl += 1;
                }
                pos = abs_s + 3 + e + 2;
            } else {
                break;
            }
        }
        let capped = tpl.min(total);
        return ((capped as f64 / total as f64) > 0.80, capped, total);
    }
    (false, 0, 0)
}

// Calibrate Subcommand

struct FileCodeStat {
    ext: String,
    loc: usize,
    comment_ratio: f64,
    fn_lengths: Vec<usize>,
    snake_hits: usize,
    camel_hits: usize,
    uniform_doc_file: bool,
    py_mojo_fns: usize,
    py_mojo_with_doc: usize,
    py_mojo_tpl_doc: usize,
    tiny_private_helpers: usize,
    errors: HashMap<&'static str, usize>,
    naming: BTreeMap<&'static str, usize>,
}

fn count_casing_hits(text: &str) -> (usize, usize) {
    let mut snake = 0usize;
    let mut camel = 0usize;
    let bytes = text.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        let b = bytes[i];
        if b.is_ascii_alphabetic() || b == b'_' {
            let start = i;
            i += 1;
            while i < bytes.len() && is_ident_char(bytes[i]) {
                i += 1;
            }
            let tok = &bytes[start..i];
            if tok[0].is_ascii_lowercase() {
                if tok.contains(&b'_') && tok.len() >= 3 && tok.iter().all(|&c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == b'_') && !tok.ends_with(b"_") && !tok.windows(2).any(|w| w == b"__") {
                    snake += 1;
                } else if tok.iter().any(|c| c.is_ascii_uppercase()) {
                    camel += 1;
                }
            }
        } else {
            i += 1;
        }
    }
    (snake, camel)
}

fn analyze_one_code_file(_rel: &str, path: &Path) -> Option<FileCodeStat> {
    let text = fs::read_to_string(path).ok()?;
    let ext = ext_lower(path);
    let stem = path.file_stem().and_then(|s| s.to_str()).unwrap_or("");
    let lines: Vec<&str> = text.lines().collect();
    let non_empty: Vec<&str> = lines.iter().copied().filter(|l| !l.trim().is_empty()).collect();
    if non_empty.is_empty() {
        return None;
    }

    let c_prefix = if HASH_COMMENT_EXTS.contains(&ext.as_str()) {
        "#"
    } else if SLASH_COMMENT_EXTS.contains(&ext.as_str()) {
        "//"
    } else {
        "--"
    };
    let comment_lines = non_empty.iter().filter(|l| l.trim_start().starts_with(c_prefix)).count();
    let comment_ratio = comment_lines as f64 / non_empty.len() as f64;
    let (snake_hits, camel_hits) = count_casing_hits(&text);

    let mut stat = FileCodeStat {
        ext: format!(".{ext}"),
        loc: non_empty.len(),
        comment_ratio,
        fn_lengths: Vec::new(),
        snake_hits,
        camel_hits,
        uniform_doc_file: false,
        py_mojo_fns: 0,
        py_mojo_with_doc: 0,
        py_mojo_tpl_doc: 0,
        tiny_private_helpers: 0,
        errors: HashMap::new(),
        naming: BTreeMap::new(),
    };
    record_symbol_naming(stem, false, true, &mut stat.naming);
    let (_comments, masked) = extract_comments_and_masked(&text, &ext);

    if ext == "py" {
        let py = parse_python_module(&text, &masked);
        let mut file_tpl = 0usize;
        for f in &py.funcs {
            record_symbol_naming(&f.name, false, false, &mut stat.naming);
            let span = f.end_line.saturating_sub(f.start_line) + 1;
            stat.fn_lengths.push(span);
            stat.py_mojo_fns += 1;
            if f.top_level && span <= 7 && f.name.starts_with('_') && !(f.name.starts_with("__") && f.name.ends_with("__")) {
                stat.tiny_private_helpers += 1;
            }
            if f.doc_lines > 0 {
                stat.py_mojo_with_doc += 1;
                if f.has_template_doc {
                    stat.py_mojo_tpl_doc += 1;
                    file_tpl += 1;
                }
            }
        }
        for c in &py.classes {
            record_symbol_naming(&c.name, true, false, &mut stat.naming);
        }
        if py.funcs.len() >= 5 && (file_tpl as f64 / py.funcs.len() as f64) > 0.80 {
            stat.uniform_doc_file = true;
        }
        if py.custom_exc_count > 0 { stat.errors.insert("py_custom_exceptions", py.custom_exc_count); }
        if py.raise_count > 0 { stat.errors.insert("py_raise", py.raise_count); }
        if py.assert_count > 0 { stat.errors.insert("py_assert", py.assert_count); }
        if py.broad_except_count > 0 { stat.errors.insert("py_broad_except", py.broad_except_count); }
        if py.narrow_except_count > 0 { stat.errors.insert("py_narrow_except", py.narrow_except_count); }
    } else if ext == "mojo" {
        let mut file_fns = 0usize;
        let mut file_tpl = 0usize;
        for (idx, ln) in lines.iter().enumerate() {
            let trimmed = ln.trim_start();
            let base_ind = ln.len() - trimmed.len();
            let after = trimmed.strip_prefix("async ").map(str::trim_start).unwrap_or(trimmed);
            let Some(rest) = after.strip_prefix("def ").or_else(|| after.strip_prefix("fn ")) else {
                continue;
            };
            let nm: String = rest.trim_start().chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if nm.is_empty() {
                continue;
            }
            record_symbol_naming(&nm, false, false, &mut stat.naming);
            stat.py_mojo_fns += 1;
            file_fns += 1;
            let mut end_idx = idx;
            for (j, jl) in lines.iter().enumerate().skip(idx + 1) {
                let s = jl.trim();
                if s.is_empty() {
                    continue;
                }
                let jind = jl.len() - jl.trim_start().len();
                if jind <= base_ind && !s.starts_with('#') {
                    break;
                }
                end_idx = j;
            }
            stat.fn_lengths.push(end_idx - idx + 1);
            let win_end = lines.len().min(idx + 25);
            let win = lines[idx + 1..win_end].join("\n");
            if win.trim_start().starts_with("\"\"\"") || win.trim_start().starts_with("'''") {
                stat.py_mojo_with_doc += 1;
                if is_template_doc(&win) {
                    stat.py_mojo_tpl_doc += 1;
                    file_tpl += 1;
                }
            }
        }
        if file_fns >= 5 && (file_tpl as f64 / file_fns as f64) > 0.80 {
            stat.uniform_doc_file = true;
        }
    } else {
        let mlines: Vec<&str> = masked.lines().collect();
        let bfns = scan_brace_fns(&mlines);
        for f in &bfns {
            stat.fn_lengths.push(f.span);
            record_symbol_naming(&f.name, false, false, &mut stat.naming);
        }
        for (_, sym, is_type) in extract_decl_symbols(&masked, &ext) {
            if is_type {
                record_symbol_naming(&sym, true, false, &mut stat.naming);
            }
        }
        if ext == "rs" {
            let mut tries = 0usize;
            let bytes = masked.as_bytes();
            for i in 1..bytes.len() {
                if bytes[i] == b'?' && (bytes[i - 1].is_ascii_alphanumeric() || matches!(bytes[i - 1], b'_' | b')' | b']')) {
                    tries += 1;
                }
            }
            if tries > 0 { stat.errors.insert("rs_try_operator", tries); }
            let unwraps = masked.matches(".unwrap(").count() + masked.matches(".expect(").count();
            if unwraps > 0 { stat.errors.insert("rs_unwrap_expect", unwraps); }
            let discards = find_swallowed_rs_go(&masked, "rs", &lines, false).len();
            if discards > 0 { stat.errors.insert("rs_discarded_result", discards); }
            for f in &bfns {
                if !f.is_indented && !f.mods.contains("pub") && f.name != "main" && f.span <= 7 {
                    let mut is_test = false;
                    let mut k = f.start_line.saturating_sub(2);
                    loop {
                        let prev = lines.get(k).map(|s| s.trim()).unwrap_or("");
                        if prev.is_empty() || prev.starts_with("//") {
                            if k == 0 { break; }
                            k -= 1;
                            continue;
                        }
                        if prev.starts_with("#[") {
                            if prev.contains("test") || prev.contains("bench") {
                                is_test = true;
                                break;
                            }
                            if k == 0 { break; }
                            k -= 1;
                            continue;
                        }
                        break;
                    }
                    if !is_test {
                        stat.tiny_private_helpers += 1;
                    }
                }
            }
        } else if ext == "go" {
            let err_chk = masked.matches("err != nil").count();
            if err_chk > 0 { stat.errors.insert("go_err_check", err_chk); }
            let fmt_err = masked.matches("fmt.Errorf(").count();
            if fmt_err > 0 { stat.errors.insert("go_fmt_errorf", fmt_err); }
            let blank_err = find_swallowed_rs_go(&masked, "go", &lines, false).len();
            if blank_err > 0 { stat.errors.insert("go_blank_err", blank_err); }
            for f in &bfns {
                if !f.is_indented && f.name != "main" && f.name != "init" && f.span <= 7 {
                    let first = f.name.as_bytes().first().copied().unwrap_or(b'A');
                    if first.is_ascii_lowercase() || first == b'_' {
                        stat.tiny_private_helpers += 1;
                    }
                }
            }
        } else if JS_TS_EXTS.contains(&ext.as_str()) {
            let catches = find_swallowed_js_catches(&text, &masked).len();
            let all_catches = masked.matches("catch").count();
            if all_catches > 0 { stat.errors.insert("ts_try_catch", all_catches.max(catches)); }
            let (is_uni, _, _) = has_uniform_docstrings(&text, &masked, &ext);
            if is_uni {
                stat.uniform_doc_file = true;
            }
            for f in &bfns {
                if !f.is_indented && !f.mods.contains("export") && f.span <= 7 {
                    let first = f.name.as_bytes().first().copied().unwrap_or(b'a');
                    if !((ext == "tsx" || ext == "jsx") && first.is_ascii_uppercase()) {
                        stat.tiny_private_helpers += 1;
                    }
                }
            }
        }
    }
    Some(stat)
}

fn median_usize(vals: &[usize]) -> f64 {
    if vals.is_empty() {
        return 0.0;
    }
    let mut s = vals.to_vec();
    s.sort_unstable();
    let m = s.len() / 2;
    if s.len() % 2 == 1 {
        s[m] as f64
    } else {
        (s[m - 1] + s[m]) as f64 / 2.0
    }
}

fn median_f64(vals: &[f64]) -> f64 {
    if vals.is_empty() {
        return 0.0;
    }
    let mut s = vals.to_vec();
    s.sort_by(|a, b| a.total_cmp(b));
    let m = s.len() / 2;
    if s.len() % 2 == 1 { s[m] } else { (s[m - 1] + s[m]) / 2.0 }
}

fn round_dec(v: f64, decimals: i32) -> f64 {
    let f = 10f64.powi(decimals);
    (v * f).round() / f
}

fn analyze_git_fingerprint(root: &Path, limit: usize) -> JsonVal {
    let fmt = "--format=%H%x1f%ai%x1f%an%x1f%ae%x1f%G?%x1f%s%x1f%b%x1e";
    let lim_arg = format!("-n{limit}");
    let (log_res, stat_res) = thread::scope(|s| {
        let h_log = s.spawn(|| run_cmd_capture("git", &["log", &lim_arg, fmt], root));
        let h_stat = s.spawn(|| run_cmd_capture("git", &["log", &lim_arg, "--shortstat", "--format=format:COMMIT"], root));
        (h_log.join().ok().flatten(), h_stat.join().ok().flatten())
    });
    let Some((0, raw)) = log_res else {
        return JsonVal::Obj(vec![("has_git_history".to_string(), JsonVal::Bool(false))]);
    };
    if raw.trim().is_empty() {
        return JsonVal::Obj(vec![("has_git_history".to_string(), JsonVal::Bool(false))]);
    }

    let mut subj_words = Vec::new();
    let mut subj_chars = Vec::new();
    let mut conv = 0usize;
    let mut scoped = 0usize;
    let mut lower_start = 0usize;
    let mut with_body = 0usize;
    let mut hours: HashMap<String, usize> = HashMap::new();
    let mut tz_offsets: HashMap<String, usize> = HashMap::new();
    let mut sigs: HashMap<String, usize> = HashMap::new();
    let mut authors: HashMap<String, usize> = HashMap::new();
    let mut sample_subjects = Vec::new();

    for rec in raw.split('\x1e') {
        let rec = rec.trim_matches('\n');
        if rec.trim().is_empty() {
            continue;
        }
        let parts: Vec<&str> = rec.split('\x1f').collect();
        if parts.len() < 7 {
            continue;
        }
        let (_sha, ai, an, ae, sig, subj, body) = (parts[0], parts[1], parts[2], parts[3], parts[4], parts[5].trim(), parts[6]);
        if subj.is_empty() {
            continue;
        }
        if sample_subjects.len() < 8 {
            sample_subjects.push(JsonVal::Str(subj.to_string()));
        }
        subj_words.push(subj.split_whitespace().count());
        subj_chars.push(subj.chars().count());
        let is_conv = subj.find(": ").is_some_and(|colon| {
            let head = subj[..colon].strip_suffix('!').unwrap_or(&subj[..colon]);
            let kind = head.split('(').next().unwrap_or(head);
            matches!(kind, "feat" | "fix" | "docs" | "style" | "refactor" | "perf" | "test" | "build" | "ci" | "chore" | "revert")
        });
        if is_conv {
            conv += 1;
        } else if is_scoped_subject(subj) {
            scoped += 1;
        }
        if subj.chars().next().is_some_and(|c| c.is_lowercase()) {
            lower_start += 1;
        }
        if !body.trim().is_empty() {
            with_body += 1;
        }
        *sigs.entry(sig.to_string()).or_insert(0) += 1;
        *authors.entry(format!("{an} <{ae}>")).or_insert(0) += 1;
        let ai_t = ai.trim();
        if ai_t.len() >= 19 {
            if let Some(h_str) = ai_t.get(11..13) {
                if let Ok(h_num) = h_str.parse::<u32>() {
                    *hours.entry(h_num.to_string()).or_insert(0) += 1;
                }
            }
            if ai_t.len() >= 5 {
                let tz_s = &ai_t[ai_t.len() - 5..];
                *tz_offsets.entry(tz_s.to_string()).or_insert(0) += 1;
            }
        }
    }

    let n = subj_words.len();
    if n == 0 {
        return JsonVal::Obj(vec![("has_git_history".to_string(), JsonVal::Bool(false))]);
    }

    let mut diff_lines = Vec::new();
    if let Some((0, stat_raw)) = stat_res {
        let mut cur = 0usize;
        let mut in_c = false;
        for line in stat_raw.lines() {
            if line == "COMMIT" {
                if in_c { diff_lines.push(cur); }
                cur = 0;
                in_c = true;
                continue;
            }
            cur += parse_shortstat_line(line);
        }
        if in_c {
            diff_lines.push(cur);
        }
    }

    let top_n_obj = |m: HashMap<String, usize>, k: usize| -> JsonVal {
        let mut v: Vec<(String, usize)> = m.into_iter().collect();
        v.sort_by(|a, b| b.1.cmp(&a.1).then_with(|| a.0.cmp(&b.0)));
        v.truncate(k);
        JsonVal::Obj(v.into_iter().map(|(x, c)| (x, JsonVal::Int(c as i64))).collect())
    };

    JsonVal::Obj(vec![
        ("has_git_history".to_string(), JsonVal::Bool(true)),
        ("commits_inspected".to_string(), JsonVal::Int(n as i64)),
        ("top_authors".to_string(), top_n_obj(authors, 3)),
        ("tz_offsets".to_string(), top_n_obj(tz_offsets, 3)),
        ("signing".to_string(), top_n_obj(sigs, 8)),
        ("subject_words_median".to_string(), JsonVal::Num(round_dec(median_usize(&subj_words), 1))),
        ("subject_chars_median".to_string(), JsonVal::Int(median_usize(&subj_chars).round() as i64)),
        ("conventional_ratio".to_string(), JsonVal::Num(round_dec(conv as f64 / n as f64, 3))),
        ("scoped_prefix_ratio".to_string(), JsonVal::Num(round_dec(scoped as f64 / n as f64, 3))),
        ("lowercase_start_ratio".to_string(), JsonVal::Num(round_dec(lower_start as f64 / n as f64, 3))),
        ("with_body_ratio".to_string(), JsonVal::Num(round_dec(with_body as f64 / n as f64, 3))),
        ("diff_lines_median".to_string(), JsonVal::Int(median_usize(&diff_lines).round() as i64)),
        ("active_hours_top5".to_string(), top_n_obj(hours, 5)),
        ("sample_subjects".to_string(), JsonVal::Arr(sample_subjects)),
    ])
}

fn is_scoped_subject(s: &str) -> bool {
    let Some(colon) = s.find(": ") else {
        return false;
    };
    if colon == 0 || s[colon + 2..].trim().is_empty() {
        return false;
    }
    s[..colon].bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || matches!(b, b'_' | b'/' | b'-' | b','))
}

fn parse_shortstat_line(line: &str) -> usize {
    let mut sum = 0usize;
    let parts: Vec<&str> = line.split(',').collect();
    for p in parts {
        let t = p.trim();
        if t.contains("insertion") || t.contains("deletion") {
            if let Some(num) = t.split_whitespace().next().and_then(|s| s.parse::<usize>().ok()) {
                sum += num;
            }
        }
    }
    sum
}

fn cmd_calibrate(args: &[String]) -> i32 {
    let mut repo_arg = ".".to_string();
    let mut commits: usize = 30;
    let mut max_files: usize = 200;

    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                println!("usage: calibrate_repo [--repo DIR] [--commits N] [--max-files N]");
                return 0;
            }
            "--repo" if i + 1 < args.len() => {
                repo_arg = args[i + 1].clone();
                i += 2;
            }
            "--commits" if i + 1 < args.len() => {
                commits = args[i + 1].parse().unwrap_or(30).max(1);
                i += 2;
            }
            "--max-files" if i + 1 < args.len() => {
                max_files = args[i + 1].parse().unwrap_or(200).max(1);
                i += 2;
            }
            other => {
                if let Some(v) = other.strip_prefix("--repo=") {
                    repo_arg = v.to_string();
                } else if let Some(v) = other.strip_prefix("--commits=") {
                    commits = v.parse().unwrap_or(30).max(1);
                } else if let Some(v) = other.strip_prefix("--max-files=") {
                    max_files = v.parse().unwrap_or(200).max(1);
                } else if !other.starts_with('-') {
                    repo_arg = other.to_string();
                } else {
                    eprintln!("error: unknown argument: {other}");
                    return 2;
                }
                i += 1;
            }
        }
    }

    let root = fs::canonicalize(&repo_arg).unwrap_or_else(|_| PathBuf::from(&repo_arg));
    let (manifests, git_val, all_files) = thread::scope(|s| {
        let h_man = s.spawn(|| extract_manifests(&root));
        let h_git = s.spawn(|| analyze_git_fingerprint(&root, commits));
        let h_files = s.spawn(|| discover_files(&root, true));
        (
            h_man.join().unwrap_or_else(|_| JsonVal::Obj(Vec::new())),
            h_git.join().unwrap_or_else(|_| JsonVal::Obj(Vec::new())),
            h_files.join().unwrap_or_default(),
        )
    });
    let src_files: Vec<(String, PathBuf)> = all_files
        .into_iter()
        .filter(|(_, p)| is_code_ext(&ext_lower(p)))
        .take(max_files)
        .collect();

    let next_idx = AtomicUsize::new(0);
    let stats = thread::scope(|s| {
        let threads = worker_threads(src_files.len());
        let src_ref = &src_files;
        let idx_ref = &next_idx;
        let mut handles = Vec::with_capacity(threads);
        for _ in 0..threads {
            handles.push(s.spawn(move || {
                let mut local = Vec::new();
                loop {
                    let k = idx_ref.fetch_add(1, Ordering::Relaxed);
                    if k >= src_ref.len() {
                        break;
                    }
                    let (rel, path) = &src_ref[k];
                    if let Some(st) = analyze_one_code_file(rel, path) {
                        local.push(st);
                    }
                }
                local
            }));
        }
        let mut all_stats = Vec::new();
        for h in handles {
            if let Ok(part) = h.join() {
                all_stats.extend(part);
            }
        }
        all_stats
    });

    let code_val = aggregate_code_stats(&stats);
    let files_scanned = stats.len();
    let git_commits = git_val
        .get("commits_inspected")
        .and_then(|v| match v { JsonVal::Int(n) => Some(*n as usize), _ => None })
        .unwrap_or(0);
    let mode_hint = if files_scanned <= 3 && git_commits <= 2 { "greenfield" } else { "brownfield" };

    let report = JsonVal::Obj(vec![
        ("repo".to_string(), JsonVal::Str(root.to_string_lossy().into_owned())),
        ("mode_hint".to_string(), JsonVal::Str(mode_hint.to_string())),
        ("manifests".to_string(), manifests),
        ("code".to_string(), code_val),
        ("git".to_string(), git_val),
    ]);
    let mut buf = String::new();
    report.write_pretty(&mut buf, 0);
    write_stdout_line(&buf);
    0
}

fn aggregate_code_stats(stats: &[FileCodeStat]) -> JsonVal {
    if stats.is_empty() {
        return JsonVal::Obj(vec![("files_scanned".to_string(), JsonVal::Int(0))]);
    }
    let mut ext_counts: HashMap<String, usize> = HashMap::new();
    let mut locs = Vec::with_capacity(stats.len());
    let mut ratios = Vec::with_capacity(stats.len());
    let mut fn_lens = Vec::new();
    let mut snake_total = 0usize;
    let mut camel_total = 0usize;
    let mut uniform_docs = 0usize;
    let mut py_mojo_fns = 0usize;
    let mut py_mojo_doc = 0usize;
    let mut py_mojo_tpl = 0usize;
    let mut tiny_priv = 0usize;
    let mut err_totals: BTreeMap<&'static str, usize> = BTreeMap::new();
    let mut name_totals: BTreeMap<&'static str, usize> = BTreeMap::new();

    for st in stats {
        *ext_counts.entry(st.ext.clone()).or_insert(0) += 1;
        locs.push(st.loc);
        ratios.push(st.comment_ratio);
        fn_lens.extend_from_slice(&st.fn_lengths);
        snake_total += st.snake_hits;
        camel_total += st.camel_hits;
        if st.uniform_doc_file {
            uniform_docs += 1;
        }
        py_mojo_fns += st.py_mojo_fns;
        py_mojo_doc += st.py_mojo_with_doc;
        py_mojo_tpl += st.py_mojo_tpl_doc;
        tiny_priv += st.tiny_private_helpers;
        for (k, v) in &st.errors {
            *err_totals.entry(*k).or_insert(0) += *v;
        }
        for (k, v) in &st.naming {
            *name_totals.entry(*k).or_insert(0) += *v;
        }
    }

    let mut langs_vec: Vec<(String, usize)> = ext_counts.into_iter().collect();
    langs_vec.sort_by(|a, b| b.1.cmp(&a.1).then_with(|| a.0.cmp(&b.0)));
    langs_vec.truncate(6);
    let langs_obj = JsonVal::Obj(langs_vec.into_iter().map(|(e, c)| (e, JsonVal::Int(c as i64))).collect());

    let loc_max = locs.iter().copied().max().unwrap_or(0);
    let fn_count = fn_lens.len();
    let fn_mean = if fn_count > 0 {
        round_dec(fn_lens.iter().sum::<usize>() as f64 / fn_count as f64, 1)
    } else {
        0.0
    };
    let mut sorted_fns = fn_lens.clone();
    sorted_fns.sort_unstable();
    let p90 = if sorted_fns.is_empty() {
        0
    } else {
        let idx = ((0.9 * (sorted_fns.len() - 1) as f64).round() as usize).min(sorted_fns.len() - 1);
        sorted_fns[idx]
    };

    let min_cr = ratios.iter().copied().fold(f64::INFINITY, f64::min);
    let max_cr = ratios.iter().copied().fold(f64::NEG_INFINITY, f64::max);
    let total_id = snake_total + camel_total;
    let snake_r = if total_id > 0 { round_dec(snake_total as f64 / total_id as f64, 3) } else { 0.0 };
    let camel_r = if total_id > 0 { round_dec(camel_total as f64 / total_id as f64, 3) } else { 0.0 };

    let mut fields = vec![
        ("files_scanned".to_string(), JsonVal::Int(stats.len() as i64)),
        ("languages".to_string(), langs_obj),
        ("file_loc_median".to_string(), JsonVal::Int(median_usize(&locs).round() as i64)),
        ("file_loc_max".to_string(), JsonVal::Int(loc_max as i64)),
        ("fn_count".to_string(), JsonVal::Int(fn_count as i64)),
        ("fn_loc_mean".to_string(), JsonVal::Num(fn_mean)),
        ("fn_loc_median".to_string(), JsonVal::Int(median_usize(&fn_lens).round() as i64)),
        ("fn_loc_p90".to_string(), JsonVal::Int(p90 as i64)),
        ("comment_ratio_median".to_string(), JsonVal::Num(round_dec(median_f64(&ratios), 3))),
        (
            "comment_ratio_range".to_string(),
            JsonVal::Arr(vec![JsonVal::Num(round_dec(min_cr, 3)), JsonVal::Num(round_dec(max_cr, 3))]),
        ),
        (
            "casing".to_string(),
            JsonVal::Obj(vec![
                ("snake_ratio".to_string(), JsonVal::Num(snake_r)),
                ("camel_ratio".to_string(), JsonVal::Num(camel_r)),
            ]),
        ),
        ("uniform_docstring_files".to_string(), JsonVal::Int(uniform_docs as i64)),
        (
            "error_idioms".to_string(),
            JsonVal::Obj(err_totals.into_iter().map(|(k, v)| (k.to_string(), JsonVal::Int(v as i64))).collect()),
        ),
        (
            "naming_patterns".to_string(),
            JsonVal::Obj(name_totals.into_iter().map(|(k, v)| (k.to_string(), JsonVal::Int(v as i64))).collect()),
        ),
    ];
    if tiny_priv > 0 {
        fields.push(("tiny_private_helpers".to_string(), JsonVal::Int(tiny_priv as i64)));
    }
    if py_mojo_fns > 0 {
        fields.push(("py_mojo_docstring_ratio".to_string(), JsonVal::Num(round_dec(py_mojo_doc as f64 / py_mojo_fns as f64, 3))));
        fields.push(("docstring_template_ratio".to_string(), JsonVal::Num(round_dec(py_mojo_tpl as f64 / py_mojo_fns as f64, 3))));
    }
    JsonVal::Obj(fields)
}

// Audit Subcommand

#[derive(Clone, Copy, PartialEq, Eq)]
enum Severity {
    Error,
    Warning,
}

#[derive(Clone)]
struct Finding {
    rule_id: &'static str,
    severity: Severity,
    file: Option<String>,
    line: usize,
    message: String,
}

impl Finding {
    fn formatted(&self) -> String {
        format!("{}: {}", self.rule_id, self.message)
    }
}

struct CraftScope {
    incremental: bool,
    touched_files: HashSet<String>,
    added_lines: HashMap<String, HashSet<usize>>,
    prior_symbols: HashMap<String, HashSet<String>>,
    established_naming: HashSet<&'static str>,
    established_uniform_docs: bool,
}

fn parse_diff_added_lines(diff: &str) -> HashSet<usize> {
    let mut added = HashSet::new();
    for line in diff.lines() {
        if let Some(rest) = line.strip_prefix("@@ ") {
            if let Some(plus_pos) = rest.find('+') {
                let after = &rest[plus_pos + 1..];
                let end = after.find(' ').unwrap_or(after.len());
                let spec = &after[..end];
                let (s_str, c_str) = spec.split_once(',').unwrap_or((spec, "1"));
                if let (Ok(start), Ok(count)) = (s_str.parse::<usize>(), c_str.parse::<usize>()) {
                    for k in start..(start + count) {
                        added.insert(k);
                    }
                }
            }
        }
    }
    added
}

fn build_craft_scope(
    root: &Path,
    files: &[(String, PathBuf)],
    git_present: bool,
    base_rev: Option<&str>,
    all_files: bool,
    strict_craft: bool,
) -> CraftScope {
    let mut scope = CraftScope {
        incremental: false,
        touched_files: HashSet::new(),
        added_lines: HashMap::new(),
        prior_symbols: HashMap::new(),
        established_naming: HashSet::new(),
        established_uniform_docs: false,
    };
    if strict_craft || !git_present {
        return scope;
    }
    if !matches!(run_cmd_capture("git", &["rev-parse", "--verify", "HEAD"], root), Some((0, _))) {
        return scope;
    }

    let mut ref_name: Option<String> = base_rev.map(|s| s.to_string());
    let mut touched = HashSet::new();
    if let Some(r) = base_rev {
        if let Some((0, diff_files)) = run_cmd_capture("git", &["diff", "--name-only", "--diff-filter=ACMR", r], root) {
            for ln in diff_files.lines().map(str::trim).filter(|s| !s.is_empty()) {
                touched.insert(ln.to_string());
            }
        }
        if let Some((0, untracked)) = run_cmd_capture("git", &["ls-files", "--others", "--exclude-standard"], root) {
            for ln in untracked.lines().map(str::trim).filter(|s| !s.is_empty()) {
                touched.insert(ln.to_string());
            }
        }
    } else if !all_files {
        if let Some((0, st)) = run_cmd_capture("git", &["status", "--porcelain", "-uall"], root) {
            if !st.trim().is_empty() {
                ref_name = Some("HEAD".to_string());
                for ln in st.lines() {
                    if ln.len() < 4 {
                        continue;
                    }
                    let mut entry = ln[3..].trim();
                    if let Some((_, rhs)) = entry.split_once(" -> ") {
                        entry = rhs.trim();
                    }
                    let entry = entry.trim_matches('"');
                    if !entry.is_empty() && !should_skip_rel(entry) {
                        touched.insert(entry.to_string());
                    }
                }
            }
        }
    }

    let Some(active_ref) = ref_name else {
        return scope;
    };
    if touched.is_empty() && base_rev.is_none() {
        return scope;
    }

    scope.incremental = true;
    scope.touched_files = touched.clone();

    let mut cat_files: HashMap<&'static str, HashSet<String>> = HashMap::new();
    let mut cat_counts: HashMap<&'static str, usize> = HashMap::new();
    let mut uniform_baseline_files = 0usize;

    for (rel, path) in files {
        let ext = ext_lower(path);
        if !is_code_ext(&ext) {
            continue;
        }
        let stem = path.file_stem().and_then(|s| s.to_str()).unwrap_or("");
        if !touched.contains(rel) {
            let Ok(btxt) = fs::read_to_string(path) else {
                continue;
            };
            let (_, masked) = extract_comments_and_masked(&btxt, &ext);
            if let Some(mc) = classify_slop_symbol(stem, false, true) {
                cat_files.entry(mc).or_default().insert(rel.clone());
                *cat_counts.entry(mc).or_insert(0) += 1;
            }
            for (_, sym, is_type) in extract_decl_symbols(&masked, &ext) {
                if let Some(sc) = classify_slop_symbol(&sym, is_type, false) {
                    cat_files.entry(sc).or_default().insert(rel.clone());
                    *cat_counts.entry(sc).or_insert(0) += 1;
                }
            }
            if has_uniform_docstrings(&btxt, &masked, &ext).0 {
                uniform_baseline_files += 1;
            }
        } else {
            let spec = format!("{active_ref}:{rel}");
            if let Some((0, old_txt)) = run_cmd_capture("git", &["show", &spec], root) {
                let (_, old_masked) = extract_comments_and_masked(&old_txt, &ext);
                let mut old_syms = HashSet::new();
                old_syms.insert(format!("__module__:{stem}"));
                for (_, sym, is_type) in extract_decl_symbols(&old_masked, &ext) {
                    if let Some(sc) = classify_slop_symbol(&sym, is_type, false) {
                        cat_files.entry(sc).or_default().insert(rel.clone());
                        *cat_counts.entry(sc).or_insert(0) += 1;
                    }
                    old_syms.insert(sym);
                }
                scope.prior_symbols.insert(rel.clone(), old_syms);
                if has_uniform_docstrings(&old_txt, &old_masked, &ext).0 {
                    uniform_baseline_files += 1;
                }
                if let Some((0, diff_out)) = run_cmd_capture("git", &["diff", "-U0", &active_ref, "--", rel], root) {
                    scope.added_lines.insert(rel.clone(), parse_diff_added_lines(&diff_out));
                }
            } else if let Ok(cur_txt) = fs::read_to_string(path) {
                let nlines = cur_txt.lines().count();
                scope.added_lines.insert(rel.clone(), (1..=nlines).collect());
            }
        }
    }

    for (cat, total) in cat_counts {
        if total >= 3 && cat_files.get(cat).map(|s| s.len()).unwrap_or(0) >= 2 {
            scope.established_naming.insert(cat);
        }
    }
    if uniform_baseline_files >= 3 {
        scope.established_uniform_docs = true;
    }
    scope
}

// CommonMark-aware fenced + multi-backtick code stripper preserving line count.
fn strip_markdown_code(text: &str) -> String {
    let bytes = text.as_bytes();
    let n = bytes.len();
    let mut out = vec![b' '; n];
    let mut i = 0usize;

    while i < n {
        // Check fenced code block at line start (optional up to 3 spaces)
        let at_line_start = i == 0 || bytes[i - 1] == b'\n';
        if at_line_start {
            let mut k = i;
            while k < n && k - i < 3 && bytes[k] == b' ' {
                k += 1;
            }
            if k + 2 < n && ((bytes[k] == b'`' && bytes[k + 1] == b'`' && bytes[k + 2] == b'`')
                || (bytes[k] == b'~' && bytes[k + 1] == b'~' && bytes[k + 2] == b'~'))
            {
                let fchar = bytes[k];
                let mut flen = 0usize;
                while k + flen < n && bytes[k + flen] == fchar {
                    flen += 1;
                }
                while i < n && bytes[i] != b'\n' {
                    i += 1;
                }
                while i < n {
                    if bytes[i] == b'\n' {
                        out[i] = b'\n';
                        i += 1;
                        let mut c = i;
                        while c < n && c - i < 3 && bytes[c] == b' ' {
                            c += 1;
                        }
                        let mut run = 0usize;
                        while c + run < n && bytes[c + run] == fchar {
                            run += 1;
                        }
                        if run >= flen {
                            let rest_start = c + run;
                            let mut r = rest_start;
                            while r < n && (bytes[r] == b' ' || bytes[r] == b'\t') {
                                r += 1;
                            }
                            if r == n || bytes[r] == b'\n' {
                                i = r;
                                break;
                            }
                        }
                    } else {
                        i += 1;
                    }
                }
                continue;
            }
        }

        // Inline backtick code span: match exact backtick run length `k`.
        if bytes[i] == b'`' {
            let mut k = 0usize;
            while i + k < n && bytes[i + k] == b'`' {
                k += 1;
            }
            let search_start = i + k;
            let mut j = search_start;
            let mut found_end = None;
            while j < n {
                if bytes[j] == b'`' {
                    let mut m = 0usize;
                    while j + m < n && bytes[j + m] == b'`' {
                        m += 1;
                    }
                    if m == k {
                        found_end = Some(j + m);
                        break;
                    }
                    j += m;
                } else {
                    j += 1;
                }
            }
            if let Some(end_pos) = found_end {
                for p in i..end_pos {
                    if bytes[p] == b'\n' {
                        out[p] = b'\n';
                    }
                }
                i = end_pos;
                continue;
            }
            for p in i..search_start {
                out[p] = bytes[p];
            }
            i = search_start;
            continue;
        }

        out[i] = bytes[i];
        i += 1;
    }

    String::from_utf8(out).unwrap_or_else(|e| String::from_utf8_lossy(&e.into_bytes()).into_owned())
}

fn contains_ai_trailer(text: &str) -> Option<usize> {
    let tb = text.as_bytes();
    let has_ci_hint = tb.windows(8).any(|w| {
        w.eq_ignore_ascii_case(b"co-autho")
            || w.eq_ignore_ascii_case(b"generat")
            || w.eq_ignore_ascii_case(b"anthropi")
            || w.eq_ignore_ascii_case(b"cursorag")
    });
    if !has_ci_hint {
        return None;
    }
    let coauth_pfx = concat!("co-authored-", "by:");
    let anthropic_mail = concat!("noreply@", "anthropic.com");
    let cursor_tok = concat!("cursor", "agent");
    let models = [
        "claude", "anthropic", "gpt", "openai", "gemini", "copilot",
        "cursor", "windsurf", "devin", "codex", "aider", "antigravity",
    ];
    for (idx, line) in text.lines().enumerate() {
        let low = line.to_ascii_lowercase();
        if low.contains(anthropic_mail) || low.contains(cursor_tok) {
            return Some(idx + 1);
        }
        if let Some(pos) = low.find(coauth_pfx) {
            let tail = &low[pos + coauth_pfx.len()..];
            if models.iter().any(|m| tail.contains(m)) || contains_word_ci(tail, "ai") {
                return Some(idx + 1);
            }
        }
        for gen_pfx in ["generated with ", "generated by "] {
            if let Some(pos) = low.find(gen_pfx) {
                let tail = &low[pos + gen_pfx.len()..];
                if ["claude", "chatgpt", "gpt", "gemini", "copilot", "cursor", "ai"]
                    .iter()
                    .any(|m| tail.trim_start().starts_with(m))
                {
                    return Some(idx + 1);
                }
            }
        }
    }
    None
}

fn contains_secret_pattern(text: &str) -> Option<usize> {
    if !text.contains("BEGIN ")
        && !text.contains("AKIA")
        && !text.contains("ghp_")
        && !text.contains("github_pat_")
        && !text.contains("sk-")
    {
        return None;
    }
    let priv_headers = [
        concat!("-----BEGIN ", "PRIVATE KEY-----"),
        concat!("-----BEGIN RSA ", "PRIVATE KEY-----"),
        concat!("-----BEGIN EC ", "PRIVATE KEY-----"),
        concat!("-----BEGIN OPENSSH ", "PRIVATE KEY-----"),
    ];
    for (idx, line) in text.lines().enumerate() {
        if priv_headers.iter().any(|h| line.contains(h)) {
            return Some(idx + 1);
        }
        let b = line.as_bytes();
        // AKIA[0-9A-Z]{16}
        let mut p = 0;
        while let Some(pos) = line[p..].find("AKIA") {
            let abs = p + pos;
            let left_ok = abs == 0 || !is_ident_char(b[abs - 1]);
            if left_ok && abs + 20 <= b.len()
                && b[abs + 4..abs + 20].iter().all(|c| c.is_ascii_digit() || c.is_ascii_uppercase())
                && (abs + 20 == b.len() || !is_ident_char(b[abs + 20]))
            {
                return Some(idx + 1);
            }
            p = abs + 4;
        }
        // ghp_<36> or github_pat_<60+>
        for (pfx, min_len) in [("ghp_", 36usize), ("github_pat_", 60usize)] {
            let mut gp = 0;
            while let Some(pos) = line[gp..].find(pfx) {
                let abs = gp + pos;
                let left_ok = abs == 0 || !is_ident_char(b[abs - 1]);
                let rem_start = abs + pfx.len();
                let mut rem = rem_start;
                while rem < b.len() && (b[rem].is_ascii_alphanumeric() || (pfx == "github_pat_" && b[rem] == b'_')) {
                    rem += 1;
                }
                if left_ok && rem - rem_start >= min_len {
                    return Some(idx + 1);
                }
                gp = abs + pfx.len();
            }
        }
        // sk-(proj-|ant-)?[A-Za-z0-9_-]{32,}
        let mut sp = 0;
        while let Some(pos) = line[sp..].find("sk-") {
            let abs = sp + pos;
            let left_ok = abs == 0 || !is_ident_char(b[abs - 1]);
            if left_ok {
                let mut body = abs + 3;
                if line[body..].starts_with("proj-") {
                    body += 5;
                } else if line[body..].starts_with("ant-") {
                    body += 4;
                }
                let mut end = body;
                while end < b.len() && (b[end].is_ascii_alphanumeric() || b[end] == b'_' || b[end] == b'-') {
                    end += 1;
                }
                if end - body >= 32 {
                    return Some(idx + 1);
                }
            }
            sp = abs + 3;
        }
    }
    None
}

fn has_curly_quote(text: &str) -> Option<usize> {
    if text.is_ascii() {
        return None;
    }
    for (idx, line) in text.lines().enumerate() {
        if line.chars().any(|c| matches!(c, '\u{201c}' | '\u{201d}' | '\u{2018}' | '\u{2019}')) {
            return Some(idx + 1);
        }
    }
    None
}

fn has_emoji_char(text: &str) -> Option<usize> {
    if text.is_ascii() {
        return None;
    }
    for (idx, line) in text.lines().enumerate() {
        if line.chars().any(|c| {
            let u = c as u32;
            (0x1F300..=0x1FAFF).contains(&u) || (0x2600..=0x27BF).contains(&u)
        }) {
            return Some(idx + 1);
        }
    }
    None
}

fn is_narration_comment(comment_txt: &str) -> bool {
    let mut s = comment_txt.trim_start();
    if let Some(a) = s.strip_prefix("//") {
        s = a;
    } else if let Some(a) = s.strip_prefix('#') {
        s = a;
    } else if let Some(a) = s.strip_prefix("/*") {
        s = a;
    } else {
        return false;
    }
    let low = s.trim_start().to_ascii_lowercase();
    if let Some(after_step) = low.strip_prefix("step ") {
        let digits: usize = after_step.bytes().take_while(|b| b.is_ascii_digit()).count();
        if digits > 0 && after_step.as_bytes().get(digits) == Some(&b':') {
            return true;
        }
    }
    ["initialize the ", "loop through ", "iterate over ", "return the result"]
        .iter()
        .any(|p| low.starts_with(p))
}

fn is_banner_comment_line(line: &str) -> bool {
    let t = line.trim_start();
    let rest = if let Some(a) = t.strip_prefix("//") {
        a.trim_start()
    } else if let Some(a) = t.strip_prefix('#') {
        a.trim_start()
    } else {
        return false;
    };
    let mut run = 0usize;
    for b in rest.bytes() {
        if matches!(b, b'=' | b'-' | b'~' | b'*') {
            run += 1;
            if run >= 8 {
                return true;
            }
        } else {
            break;
        }
    }
    false
}

fn find_negated_contrast_bookend(prose: &str) -> Option<(usize, String)> {
    let neg_triggers = [
        "not just ", "isn't just ", "aren't just ", "wasn't just ",
        "not merely ", "isn't merely ", "not only about ", "not about ",
    ];
    let pivots = [
        ", it's ", "; it's ", " - it's ", ", it is ", "; it is ", " - it is ",
        ", they're ", "; they're ", ", that's ", "; that's ",
    ];
    let starters = [
        "at its core,", "in today's fast-paced ", "that's the real unlock",
    ];
    for (idx, line) in prose.lines().enumerate() {
        let low = line.to_ascii_lowercase();
        let trimmed = low.trim_start();
        for st in starters {
            if trimmed.starts_with(st) {
                return Some((idx + 1, st.to_string()));
            }
        }
        for neg in neg_triggers {
            if let Some(np) = low.find(neg) {
                let left_ok = np == 0 || !is_ident_char(low.as_bytes()[np - 1]);
                if !left_ok {
                    continue;
                }
                let after = &low[np + neg.len()..];
                let limit = after.len().min(90);
                let win = &after[..limit];
                if let Some(pv) = pivots.iter().find(|p| win.contains(**p)) {
                    return Some((idx + 1, format!("{}{}", neg.trim(), pv)));
                }
            }
        }
    }
    None
}

fn find_swallowed_js_catches(raw: &str, masked: &str) -> Vec<usize> {
    let starts = compute_line_starts(masked);
    let mb = masked.as_bytes();
    let n = mb.len();
    let mut hits = Vec::new();
    let mut pos = 0;

    while let Some(rel) = masked[pos..].find("catch") {
        let abs = pos + rel;
        pos = abs + 5;
        let left_ok = abs == 0 || !is_ident_char(mb[abs - 1]);
        let right_ok = abs + 5 >= n || !is_ident_char(mb[abs + 5]);
        if !left_ok || !right_ok {
            continue;
        }
        let mut p = abs + 5;
        while p < n && mb[p].is_ascii_whitespace() {
            p += 1;
        }
        if p < n && mb[p] == b'(' {
            let mut pd = 1isize;
            p += 1;
            while p < n && pd > 0 {
                if mb[p] == b'(' { pd += 1; } else if mb[p] == b')' { pd -= 1; }
                p += 1;
            }
            while p < n && mb[p].is_ascii_whitespace() {
                p += 1;
            }
        }
        if p >= n || mb[p] != b'{' {
            continue;
        }
        let open = p;
        let mut bd = 1isize;
        let mut j = open + 1;
        while j < n && bd > 0 {
            if mb[j] == b'{' { bd += 1; } else if mb[j] == b'}' { bd -= 1; }
            j += 1;
        }
        if bd != 0 {
            continue;
        }
        if let Some(raw_span) = raw.get(abs..j) {
            if has_ignore_note(raw_span) {
                continue;
            }
        }
        let inner = masked[open + 1..j - 1].trim();
        if inner.is_empty() || inner == ";" || is_js_console_only(inner) {
            hits.push(byte_to_line(&starts, abs));
        }
    }
    hits
}

fn is_js_console_only(inner: &str) -> bool {
    let mut any = false;
    for stmt in inner.split(';') {
        let s = stmt.trim();
        if s.is_empty() {
            continue;
        }
        let ok = ["console.log(", "console.warn(", "console.error(", "console.info(", "console.debug("]
            .iter()
            .any(|p| s.starts_with(p) && s.ends_with(')'));
        if !ok {
            return false;
        }
        any = true;
    }
    any
}

fn find_swallowed_rs_go(masked: &str, ext: &str, raw_lines: &[&str], honor_ignore: bool) -> Vec<(usize, usize)> {
    let masked = if ext == "rs" { truncate_rust_cfg_test(masked) } else { masked };
    let starts = compute_line_starts(masked);
    let mb = masked.as_bytes();
    let n = mb.len();
    let mut spans: BTreeMap<usize, usize> = BTreeMap::new();

    if ext == "rs" {
        let drop_ranges = rust_drop_byte_ranges(masked);
        let mut pos = 0;
        while let Some(rel) = masked[pos..].find("let") {
            let abs = pos + rel;
            pos = abs + 3;
            if drop_ranges.iter().any(|&(ds, de)| abs >= ds && abs < de) {
                continue;
            }
            if abs > 0 && is_ident_char(mb[abs - 1]) {
                continue;
            }
            let mut p = abs + 3;
            if p >= n || !mb[p].is_ascii_whitespace() {
                continue;
            }
            while p < n && mb[p].is_ascii_whitespace() { p += 1; }
            if mb.get(p) != Some(&b'_') {
                continue;
            }
            p += 1;
            if p < n && is_ident_char(mb[p]) {
                continue;
            }
            while p < n && mb[p].is_ascii_whitespace() { p += 1; }
            if mb.get(p) != Some(&b'=') {
                continue;
            }
            p += 1;
            while p < n && mb[p].is_ascii_whitespace() { p += 1; }
            let callee_start = p;
            while p < n && (mb[p].is_ascii_alphanumeric() || matches!(mb[p], b'_' | b'.' | b':' | b'!')) {
                p += 1;
            }
            let callee_raw = masked[callee_start..p].trim();
            let mut k = p;
            while k < n && mb[k].is_ascii_whitespace() { k += 1; }
            if masked[k..].starts_with("::<") {
                let mut ad = 0isize;
                k += 2;
                while k < n {
                    if mb[k] == b'<' { ad += 1; } else if mb[k] == b'>' {
                        ad -= 1;
                        if ad <= 0 { k += 1; break; }
                    }
                    k += 1;
                }
                while k < n && mb[k].is_ascii_whitespace() { k += 1; }
            }
            if mb.get(k) != Some(&b'(') {
                continue;
            }
            let callee_clean = callee_raw.trim_end_matches('!');
            if callee_clean.is_empty()
                || RS_FMT_CALLEES.contains(&callee_clean)
                || callee_clean.ends_with("::write")
                || callee_clean.ends_with("::writeln")
            {
                continue;
            }
            let start_l = byte_to_line(&starts, abs);
            let mut pd = 1isize;
            let mut q = k + 1;
            while q < n && pd > 0 {
                if mb[q] == b'(' { pd += 1; } else if mb[q] == b')' { pd -= 1; }
                q += 1;
            }
            let mut end_pos = q.saturating_sub(1).max(abs);
            if let Some(semi) = masked[q..].find(';') {
                let between = &masked[q..q + semi];
                if !between.contains('{') && !between.contains('}') {
                    end_pos = q + semi;
                }
            }
            let end_l = byte_to_line(&starts, end_pos);
            if honor_ignore && lines_have_ignore(raw_lines, start_l, end_l) {
                continue;
            }
            let prev = spans.get(&start_l).copied().unwrap_or(start_l);
            spans.insert(start_l, prev.max(end_l));
        }

        // Empty `if let Err(...) = ... {}`
        let mut ep = 0;
        while let Some(rel) = masked[ep..].find("if") {
            let abs = ep + rel;
            ep = abs + 2;
            if abs > 0 && is_ident_char(mb[abs - 1]) { continue; }
            let after = masked[abs + 2..].trim_start();
            let offset = masked.len() - after.len();
            if let Some(rest) = after.strip_prefix("let") {
                if rest.starts_with(char::is_whitespace) && rest.trim_start().starts_with("Err") {
                    if let Some(brace) = masked[offset..].find('{') {
                        let bpos = offset + brace;
                        if !masked[offset..bpos].contains('\n') {
                            let mut j = bpos + 1;
                            while j < n && mb[j].is_ascii_whitespace() { j += 1; }
                            if mb.get(j) == Some(&b'}') {
                                let sl = byte_to_line(&starts, abs);
                                let el = byte_to_line(&starts, j);
                                if !(honor_ignore && lines_have_ignore(raw_lines, sl, el)) {
                                    spans.entry(sl).and_modify(|e| *e = (*e).max(el)).or_insert(el);
                                }
                            }
                        }
                    }
                }
            }
        }
    } else if ext == "go" {
        for (idx, line) in masked.lines().enumerate() {
            let lno = idx + 1;
            for stmt in line.split(';') {
                let t = stmt.trim();
                if let Some((lhs, rhs)) = t.split_once('=') {
                    if rhs.starts_with('=') { continue; }
                    let l_trim = lhs.trim();
                    let blank_lhs = l_trim == "_" || l_trim.split(',').map(str::trim).all(|p| p == "_");
                    if blank_lhs {
                        let r_trim = rhs.trim();
                        if let Some(lp) = r_trim.find('(') {
                            let callee = r_trim[..lp].trim();
                            if !callee.is_empty() && !GO_FMT_CALLEES.contains(&callee) {
                                if !(honor_ignore && lines_have_ignore(raw_lines, lno, lno)) {
                                    spans.insert(lno, lno);
                                }
                            }
                        }
                    }
                }
            }
            if let Some(ep) = line.find("err != nil") {
                let after = line[ep + 10..].trim();
                if after.starts_with('{') && after[1..].trim().starts_with('}') {
                    if !(honor_ignore && lines_have_ignore(raw_lines, lno, lno)) {
                        spans.insert(lno, lno);
                    }
                }
            }
        }
    }
    spans.into_iter().collect()
}

fn lines_have_ignore(raw_lines: &[&str], start_l: usize, end_l: usize) -> bool {
    let s = start_l.saturating_sub(2);
    let e = end_l.min(raw_lines.len());
    raw_lines[s..e].iter().any(|l| has_ignore_note(l))
}

fn rust_drop_byte_ranges(masked: &str) -> Vec<(usize, usize)> {
    let mb = masked.as_bytes();
    let n = mb.len();
    let mut ranges = Vec::new();
    let mut pos = 0;
    while let Some(rel) = masked[pos..].find("impl") {
        let abs = pos + rel;
        pos = abs + 4;
        if abs > 0 && is_ident_char(mb[abs - 1]) {
            continue;
        }
        if abs + 4 < n && is_ident_char(mb[abs + 4]) {
            continue;
        }
        let Some(brace_rel) = masked[abs..].find('{') else {
            break;
        };
        let header = &masked[abs..abs + brace_rel];
        let is_drop = header.contains("Drop for ")
            || header.contains("Drop\nfor ")
            || header.contains("::Drop for ");
        if !is_drop {
            continue;
        }
        let open = abs + brace_rel;
        let mut depth = 1isize;
        let mut j = open + 1;
        while j < n && depth > 0 {
            if mb[j] == b'{' {
                depth += 1;
            } else if mb[j] == b'}' {
                depth -= 1;
            }
            j += 1;
        }
        if depth == 0 {
            ranges.push((open, j));
            pos = j;
        }
    }
    ranges
}

fn truncate_rust_cfg_test(masked: &str) -> &str {
    let mut pos = 0;
    while let Some(rel) = masked[pos..].find("#[") {
        let abs = pos + rel;
        if let Some(close) = masked[abs..].find(']') {
            let inner: String = masked[abs + 2..abs + close].chars().filter(|c| !c.is_whitespace()).collect();
            if inner == "cfg(test)" {
                return &masked[..abs];
            }
            pos = abs + close + 1;
        } else {
            break;
        }
    }
    masked
}

fn find_single_impl_abstractions(
    ext: &str,
    raw_text: &str,
    masked: &str,
    rel: &str,
    cross_users: &HashMap<String, HashSet<String>>,
    strict_craft: bool,
) -> Vec<(usize, String, String)> {
    let mut hits = Vec::new();
    if ext == "py" {
        let py = parse_python_module(raw_text, masked);
        let idents = collect_idents_in_str(raw_text);
        let mut ifaces = Vec::new();
        for c in &py.classes {
            let is_iface = c.metaclass_abc || c.bases.iter().any(|b| b == "ABC" || b == "Protocol");
            if is_iface && (strict_craft || !py.exported.contains(&c.name)) {
                ifaces.push(c);
            }
        }
        for ic in ifaces {
            if cross_users.get(&ic.name).map(|s| s.iter().filter(|f| *f != rel).count()).unwrap_or(0) > 0 {
                continue;
            }
            let impls: Vec<&str> = py.classes.iter()
                .filter(|c| c.name != ic.name && c.bases.iter().any(|b| b == &ic.name))
                .map(|c| c.name.as_str())
                .collect();
            if impls.len() == 1 {
                // Subtract declaration (1) + base reference (1)
                let extra = idents.get(&ic.name).copied().unwrap_or(0).saturating_sub(2);
                if extra <= 1 {
                    hits.push((ic.line, ic.name.clone(), impls[0].to_string()));
                }
            }
        }
        return hits;
    }

    if ext == "ts" || ext == "tsx" {
        let mut ifaces: Vec<(String, usize)> = Vec::new();
        for (idx, ln) in masked.lines().enumerate() {
            let t = ln.trim_start().strip_prefix("export ").map(str::trim_start).unwrap_or(ln.trim_start());
            if let Some(a) = t.strip_prefix("interface ").or_else(|| t.strip_prefix("abstract class ")) {
                let nm: String = a.trim_start().chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
                if !nm.is_empty() {
                    ifaces.push((nm, idx + 1));
                }
            }
        }
        if ifaces.is_empty() { return hits; }
        let mut impl_map: HashMap<String, Vec<String>> = HashMap::new();
        let mut pos = 0;
        while let Some(rel_p) = masked[pos..].find("class ") {
            let abs = pos + rel_p;
            pos = abs + 6;
            if abs > 0 && is_ident_char(masked.as_bytes()[abs - 1]) { continue; }
            let after = masked[pos..].trim_start();
            let cname: String = after.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if cname.is_empty() { continue; }
            if let Some(brace) = after.find('{') {
                let hdr = &after[..brace];
                for kw in [" implements ", " extends "] {
                    if let Some(kp) = hdr.find(kw) {
                        let clause = &hdr[kp + kw.len()..];
                        for (iname, _) in &ifaces {
                            if contains_word_ci(clause, iname) {
                                impl_map.entry(iname.clone()).or_default().push(cname.clone());
                            }
                        }
                    }
                }
            }
        }
        let idents = collect_idents_in_str(masked);
        for (iname, lno) in ifaces {
            if cross_users.get(&iname).map(|s| s.iter().filter(|f| *f != rel).count()).unwrap_or(0) > 0 {
                continue;
            }
            if let Some(impls) = impl_map.get(&iname) {
                if impls.len() == 1 {
                    let other = idents.get(&iname).copied().unwrap_or(0).saturating_sub(2);
                    if other <= 1 {
                        hits.push((lno, iname, impls[0].clone()));
                    }
                }
            }
        }
        return hits;
    }

    if ext == "rs" {
        let prod = truncate_rust_cfg_test(masked);
        let starts = compute_line_starts(prod);
        let is_mod_entry = rel.ends_with("lib.rs") || rel.ends_with("mod.rs");
        let mut traits: HashMap<String, usize> = HashMap::new();
        for (idx, ln) in prod.lines().enumerate() {
            let t = ln.trim_start();
            let (is_bare_pub, rest) = if let Some(a) = t.strip_prefix("pub ") {
                (true, a.trim_start())
            } else if let Some(a) = t.strip_prefix("pub(") {
                if let Some(c) = a.find(')') { (false, a[c + 1..].trim_start()) } else { (false, t) }
            } else {
                (false, t)
            };
            let rest = rest.strip_prefix("unsafe ").map(str::trim_start).unwrap_or(rest);
            if let Some(after) = rest.strip_prefix("trait ") {
                let tname: String = after.trim_start().chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
                if !tname.is_empty() && tname.as_bytes()[0].is_ascii_uppercase() {
                    if !strict_craft && is_mod_entry && is_bare_pub {
                        continue;
                    }
                    traits.insert(tname, idx + 1);
                }
            }
        }
        if traits.is_empty() { return hits; }
        let mut impl_map: HashMap<String, Vec<String>> = HashMap::new();
        let mut pos = 0;
        while let Some(rel_p) = prod[pos..].find("impl") {
            let abs = pos + rel_p;
            pos = abs + 4;
            if abs > 0 && is_ident_char(prod.as_bytes()[abs - 1]) { continue; }
            if prod.as_bytes().get(pos).is_some_and(|b| is_ident_char(*b)) { continue; }
            let after = &prod[pos..];
            let Some(brace) = after.find('{') else { continue; };
            let hdr = &after[..brace];
            if hdr.contains(';') { continue; }
            if let Some(for_pos) = hdr.find(" for ") {
                let trait_part = hdr[..for_pos].trim();
                let struct_part = hdr[for_pos + 5..].trim();
                let t_base = trait_part.split('<').next().unwrap_or(trait_part).trim();
                let t_name = t_base.rsplit("::").next().unwrap_or(t_base).trim();
                if traits.contains_key(t_name) {
                    let s_name: String = struct_part
                        .trim_start_matches('&')
                        .trim_start_matches("mut ")
                        .trim()
                        .split('<')
                        .next()
                        .unwrap_or("")
                        .trim()
                        .to_string();
                    if !s_name.is_empty() {
                        impl_map.entry(t_name.to_string()).or_default().push(s_name);
                    }
                }
            }
        }
        let idents = collect_idents_in_str(prod);
        for (tname, lno) in traits {
            if cross_users.get(&tname).map(|s| s.iter().filter(|f| *f != rel).count()).unwrap_or(0) > 0 {
                continue;
            }
            if let Some(impls) = impl_map.get(&tname) {
                if impls.len() == 1 {
                    let other = idents.get(&tname).copied().unwrap_or(0).saturating_sub(2);
                    if other <= 1 {
                        hits.push((lno, tname, impls[0].clone()));
                    }
                }
            }
        }
        let _ = starts;
        return hits;
    }

    if ext == "go" {
        let starts = compute_line_starts(masked);
        let mut ifaces: Vec<(String, usize, HashSet<String>)> = Vec::new();
        let mut pos = 0;
        while let Some(rel_p) = masked[pos..].find("type ") {
            let abs = pos + rel_p;
            pos = abs + 5;
            if abs > 0 && is_ident_char(masked.as_bytes()[abs - 1]) { continue; }
            let after = masked[pos..].trim_start();
            let iname: String = after.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if iname.is_empty() { continue; }
            let rem = after[iname.len()..].trim_start();
            if let Some(after_if) = rem.strip_prefix("interface") {
                let after_if = after_if.trim_start();
                if let Some(body_rest) = after_if.strip_prefix('{') {
                    let open_abs = masked.len() - body_rest.len();
                    let mut bd = 1isize;
                    let mut j = open_abs;
                    let mb = masked.as_bytes();
                    while j < mb.len() && bd > 0 {
                        if mb[j] == b'{' { bd += 1; } else if mb[j] == b'}' { bd -= 1; }
                        j += 1;
                    }
                    if bd == 0 {
                        let inner = &masked[open_abs..j - 1];
                        let mut methods = HashSet::new();
                        for part in inner.split(&[';', '\n'][..]) {
                            let pt = part.trim();
                            if !pt.is_empty() && pt.contains('(') {
                                let mname: String = pt.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
                                if !mname.is_empty() {
                                    methods.insert(mname);
                                }
                            }
                        }
                        if !methods.is_empty() {
                            ifaces.push((iname, byte_to_line(&starts, abs), methods));
                        }
                    }
                }
            }
        }
        if ifaces.is_empty() { return hits; }
        let mut struct_methods: HashMap<String, HashSet<String>> = HashMap::new();
        for ln in masked.lines() {
            let t = ln.trim_start();
            if let Some(after) = t.strip_prefix("func ") {
                let at = after.trim_start();
                if let Some(recv_rest) = at.strip_prefix('(') {
                    if let Some(rp) = recv_rest.find(')') {
                        let recv = recv_rest[..rp].trim();
                        let sname = recv.split_whitespace().last().unwrap_or("").trim_start_matches('*');
                        let sname = sname.split('[').next().unwrap_or(sname);
                        let m_part = recv_rest[rp + 1..].trim_start();
                        let mname: String = m_part.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
                        if !sname.is_empty() && !mname.is_empty() {
                            struct_methods.entry(sname.to_string()).or_default().insert(mname);
                        }
                    }
                }
            }
        }
        let idents = collect_idents_in_str(masked);
        for (iname, lno, req) in ifaces {
            if cross_users.get(&iname).map(|s| s.iter().filter(|f| *f != rel).count()).unwrap_or(0) > 0 {
                continue;
            }
            let impls: Vec<&String> = struct_methods.iter().filter(|(_, ms)| req.is_subset(ms)).map(|(sn, _)| sn).collect();
            if impls.len() == 1 {
                let other = idents.get(&iname).copied().unwrap_or(0).saturating_sub(1);
                if other <= 1 {
                    hits.push((lno, iname, impls[0].clone()));
                }
            }
        }
    }
    hits
}

fn find_fragmented_fns(
    ext: &str,
    raw_text: &str,
    masked: &str,
    rel: &str,
    all_users: &HashMap<String, HashSet<String>>,
) -> Vec<(String, usize, usize)> {
    if ext == "py" {
        let py = parse_python_module(raw_text, masked);
        let idents = collect_idents_in_str(raw_text);
        let mut cands = Vec::new();
        for f in &py.funcs {
            if !f.top_level || f.has_decorator { continue; }
            if !f.name.starts_with('_') || (f.name.starts_with("__") && f.name.ends_with("__")) {
                continue;
            }
            let body_span = (f.end_line.saturating_sub(f.start_line) + 1).saturating_sub(f.doc_lines);
            if body_span > 7 { continue; }
            if all_users.get(&f.name).map(|s| s.iter().filter(|p| *p != rel).count()).unwrap_or(0) > 0 {
                continue;
            }
            // In raw Python text, definition is `def _foo` (1 identifier token for _foo) + calls
            if idents.get(&f.name).copied().unwrap_or(0) <= 2 {
                cands.push((f.name.clone(), f.start_line, f.end_line));
            }
        }
        return cands;
    }

    let prod = if ext == "rs" { truncate_rust_cfg_test(masked) } else { masked };
    let prod_lines: Vec<&str> = prod.lines().collect();
    let bfns = scan_brace_fns(&prod_lines);
    let idents = collect_idents_in_str(prod);

    let mut js_exported: HashSet<String> = HashSet::new();
    if JS_TS_EXTS.contains(&ext) {
        let mut p = 0;
        while let Some(rel_p) = prod[p..].find("export") {
            let abs = p + rel_p;
            p = abs + 6;
            let after = prod[p..].trim_start();
            if let Some(br) = after.strip_prefix('{') {
                if let Some(cl) = br.find('}') {
                    for part in br[..cl].split(',') {
                        let tok = part.trim().split_whitespace().next().unwrap_or("");
                        if !tok.is_empty() { js_exported.insert(tok.to_string()); }
                    }
                }
            }
        }
    }

    let mut out = Vec::new();
    for f in bfns {
        if f.is_indented || f.span > 7 {
            continue;
        }
        let is_priv = match ext {
            "rs" => {
                if f.mods.contains("pub") || f.name == "main" { false }
                else {
                    let mut skip_attr = false;
                    let mut k = f.start_line.saturating_sub(2);
                    loop {
                        let prev = prod_lines.get(k).map(|s| s.trim()).unwrap_or("");
                        if prev.is_empty() || prev.starts_with("//") {
                            if k == 0 { break; }
                            k -= 1;
                            continue;
                        }
                        if prev.starts_with('#') {
                            if prev.contains("test") || prev.contains("no_mangle") || prev.contains("export_name") {
                                skip_attr = true;
                                break;
                            }
                            if k == 0 { break; }
                            k -= 1;
                            continue;
                        }
                        break;
                    }
                    !skip_attr
                }
            }
            "go" => {
                if f.name == "main" || f.name == "init" { false }
                else { f.name.as_bytes().first().is_some_and(|b| b.is_ascii_lowercase() || *b == b'_') }
            }
            _ if JS_TS_EXTS.contains(&ext) => {
                !f.mods.contains("export") && !js_exported.contains(&f.name)
            }
            "c" | "cc" | "cpp" | "h" | "hpp" => f.mods.contains("static"),
            _ => false,
        };
        if !is_priv {
            continue;
        }
        if all_users.get(&f.name).map(|s| s.iter().filter(|p| *p != rel).count()).unwrap_or(0) > 0 {
            continue;
        }
        if idents.get(&f.name).copied().unwrap_or(0) <= 2 {
            out.push((f.name, f.start_line, f.end_line));
        }
    }
    out
}

fn audit_single_file(
    rel: &str,
    path: &Path,
    text: &str,
    masked: Option<&str>,
    comments: Option<&[(usize, String)]>,
    scope: &CraftScope,
    cross_users: &HashMap<&'static str, HashMap<String, HashSet<String>>>,
    all_users: &HashMap<&'static str, HashMap<String, HashSet<String>>>,
    strict_craft: bool,
) -> Vec<Finding> {
    let mut findings = Vec::new();
    let ext = ext_lower(path);
    let lines: Vec<&str> = text.lines().collect();
    let craft_sev = if strict_craft { Severity::Error } else { Severity::Warning };

    if text.contains('\u{2014}') {
        for (idx, ln) in lines.iter().enumerate() {
            if ln.contains('\u{2014}') {
                findings.push(Finding {
                    rule_id: "EM_DASH",
                    severity: Severity::Error,
                    file: Some(rel.to_string()),
                    line: idx + 1,
                    message: format!("{rel}:{}", idx + 1),
                });
                break;
            }
        }
    }
    if let Some(lno) = contains_ai_trailer(text) {
        findings.push(Finding {
            rule_id: "AI_ATTRIBUTION_TEXT",
            severity: Severity::Error,
            file: Some(rel.to_string()),
            line: lno,
            message: format!("{rel}:{lno}"),
        });
    }
    if let Some(lno) = contains_secret_pattern(text) {
        findings.push(Finding {
            rule_id: "SECRET_PATTERN",
            severity: Severity::Error,
            file: Some(rel.to_string()),
            line: lno,
            message: format!("{rel}:{lno}"),
        });
    }

    if is_code_ext(&ext) {
        if let Some(lno) = has_curly_quote(text) {
            findings.push(Finding {
                rule_id: "SMART_QUOTES_IN_CODE",
                severity: Severity::Error,
                file: Some(rel.to_string()),
                line: lno,
                message: format!("{rel}:{lno}"),
            });
        }
        let banners = lines.iter().filter(|l| is_banner_comment_line(l)).count();
        if banners >= 2 {
            findings.push(Finding {
                rule_id: "BANNER_COMMENT_WALL",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: 1,
                message: format!("{rel} ({banners} dividers)"),
            });
        }
        let c_list = comments.unwrap_or(&[]);
        let nar_hits: Vec<usize> = c_list.iter().filter(|(_, c)| is_narration_comment(c)).map(|(l, _)| *l).collect();
        if !nar_hits.is_empty() {
            findings.push(Finding {
                rule_id: "NARRATION_COMMENT",
                severity: craft_sev,
                file: Some(rel.to_string()),
                line: nar_hits[0],
                message: format!("{rel}:{} ({} hits)", nar_hits[0], nar_hits.len()),
            });
        }
        let c_blob: String = c_list.iter().map(|(_, c)| c.as_str()).collect::<Vec<_>>().join("\n").to_ascii_lowercase();
        let mut found_cw = BTreeSet::new();
        for w in WATCHWORDS {
            if contains_word_ci(&c_blob, w) {
                found_cw.insert(*w);
            }
        }
        if found_cw.len() >= 3 {
            let sample: Vec<&str> = found_cw.into_iter().take(5).collect();
            findings.push(Finding {
                rule_id: "AI_WATCHWORD",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: 1,
                message: format!("{rel} ({})", sample.join(", ")),
            });
        }
        if let Some(lno) = has_emoji_char(text) {
            findings.push(Finding {
                rule_id: "EMOJI_LEAK",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: lno,
                message: format!("{rel}:{lno}"),
            });
        }

        let in_craft_scope = !scope.incremental || scope.touched_files.contains(rel);
        if in_craft_scope {
            let added = if scope.incremental { scope.added_lines.get(rel) } else { None };
            let prior_syms = scope.prior_symbols.get(rel);
            let non_test = !is_test_file(rel);
            let m_txt = masked.unwrap_or(text);

            // 1. COMMENT_WATCHWORD
            for (c_line, c_txt) in c_list {
                if added.is_some_and(|a| !a.contains(c_line)) {
                    continue;
                }
                let low = c_txt.to_ascii_lowercase();
                let hit = COMMENT_WATCHWORDS
                    .iter()
                    .copied()
                    .find(|w| contains_word_ci(&low, w))
                    .or_else(|| {
                        TEACHER_MARKERS.iter().copied().find(|m| {
                            c_txt.find(m).is_some_and(|p| {
                                p == 0 || matches!(c_txt.as_bytes()[p - 1], b' ' | b'\t' | b'/' | b'*' | b'#' | b'-')
                            })
                        })
                    });
                if let Some(tok) = hit {
                    findings.push(Finding {
                        rule_id: "COMMENT_WATCHWORD",
                        severity: craft_sev,
                        file: Some(rel.to_string()),
                        line: *c_line,
                        message: format!("{rel}:{c_line} ({tok})"),
                    });
                    break;
                }
            }

            // 2. PROCESS_NAMING_SLOP
            let stem = path.file_stem().and_then(|s| s.to_str()).unwrap_or("");
            if let Some(mcat) = classify_slop_symbol(stem, false, true) {
                let mod_key = format!("__module__:{stem}");
                if !prior_syms.is_some_and(|p| p.contains(&mod_key)) && !scope.established_naming.contains(mcat) {
                    findings.push(Finding {
                        rule_id: "PROCESS_NAMING_SLOP",
                        severity: craft_sev,
                        file: Some(rel.to_string()),
                        line: 1,
                        message: format!("{rel}:1 (module '{}')", path.file_name().and_then(|s| s.to_str()).unwrap_or("")),
                    });
                }
            }
            for (s_line, sym, is_type) in extract_decl_symbols(m_txt, &ext) {
                if prior_syms.is_some_and(|p| p.contains(&sym)) { continue; }
                if added.is_some_and(|a| !a.contains(&s_line)) { continue; }
                if let Some(cat) = classify_slop_symbol(&sym, is_type, false) {
                    if !scope.established_naming.contains(cat) {
                        findings.push(Finding {
                            rule_id: "PROCESS_NAMING_SLOP",
                            severity: craft_sev,
                            file: Some(rel.to_string()),
                            line: s_line,
                            message: format!("{rel}:{s_line} ({sym})"),
                        });
                    }
                }
            }

            // 3. UNIFORM_DOCSTRING_TEXTURE
            if !scope.established_uniform_docs {
                let (is_uni, tpl_cnt, fn_cnt) = has_uniform_docstrings(text, m_txt, &ext);
                if is_uni {
                    findings.push(Finding {
                        rule_id: "UNIFORM_DOCSTRING_TEXTURE",
                        severity: craft_sev,
                        file: Some(rel.to_string()),
                        line: 1,
                        message: format!("{rel} ({tpl_cnt}/{fn_cnt} functions share template headers)"),
                    });
                }
            }

            // 4, 5 & 6. Swallowed errors, single-impl abstractions, fragmented tiny helpers
            let fam = lang_family(&ext);
            let mut frag_fns = Vec::new();

            if ext == "py" {
                let py = parse_python_module(text, m_txt);
                for exc in &py.excepts {
                    if py_handler_swallows(exc, &lines) {
                        if added.is_some_and(|a| !(exc.start_line..=exc.end_line).any(|l| a.contains(&l))) {
                            continue;
                        }
                        findings.push(Finding {
                            rule_id: "SWALLOWED_EXCEPTION",
                            severity: craft_sev,
                            file: Some(rel.to_string()),
                            line: exc.start_line,
                            message: format!("{rel}:{}", exc.start_line),
                        });
                    }
                }
                if non_test {
                    if let (Some(cf), Some(au)) = (cross_users.get("py"), all_users.get("py")) {
                        for (sl, iname, impl_name) in find_single_impl_abstractions("py", text, m_txt, rel, cf, strict_craft) {
                            if added.is_some_and(|a| !a.contains(&sl) && prior_syms.is_some_and(|p| p.contains(&iname))) {
                                continue;
                            }
                            findings.push(Finding {
                                rule_id: "SINGLE_IMPL_ABSTRACTION",
                                severity: craft_sev,
                                file: Some(rel.to_string()),
                                line: sl,
                                message: format!("{rel}:{sl} ({iname} -> {impl_name})"),
                            });
                        }
                        frag_fns = find_fragmented_fns("py", text, m_txt, rel, au);
                    }
                }
            } else if JS_TS_EXTS.contains(&ext.as_str()) {
                for cline in find_swallowed_js_catches(text, m_txt) {
                    if added.is_some_and(|a| !a.contains(&cline)) { continue; }
                    findings.push(Finding {
                        rule_id: "SWALLOWED_EXCEPTION",
                        severity: craft_sev,
                        file: Some(rel.to_string()),
                        line: cline,
                        message: format!("{rel}:{cline}"),
                    });
                }
                if non_test {
                    if let (Some(cf), Some(au)) = (cross_users.get("js_ts"), all_users.get("js_ts")) {
                        if ext == "ts" || ext == "tsx" {
                            for (sl, iname, impl_name) in find_single_impl_abstractions(&ext, text, m_txt, rel, cf, strict_craft) {
                                if added.is_some_and(|a| !a.contains(&sl) && prior_syms.is_some_and(|p| p.contains(&iname))) {
                                    continue;
                                }
                                findings.push(Finding {
                                    rule_id: "SINGLE_IMPL_ABSTRACTION",
                                    severity: craft_sev,
                                    file: Some(rel.to_string()),
                                    line: sl,
                                    message: format!("{rel}:{sl} ({iname} -> {impl_name})"),
                                });
                            }
                        }
                        frag_fns = find_fragmented_fns(&ext, text, m_txt, rel, au);
                    }
                }
            } else if ext == "rs" || ext == "go" {
                for (cs, ce) in find_swallowed_rs_go(m_txt, &ext, &lines, true) {
                    if added.is_some_and(|a| !(cs..=ce).any(|l| a.contains(&l))) { continue; }
                    findings.push(Finding {
                        rule_id: "SWALLOWED_EXCEPTION",
                        severity: craft_sev,
                        file: Some(rel.to_string()),
                        line: cs,
                        message: format!("{rel}:{cs}"),
                    });
                }
                if non_test {
                    if let (Some(cf), Some(au)) = (fam.and_then(|f| cross_users.get(f)), fam.and_then(|f| all_users.get(f))) {
                        for (sl, iname, impl_name) in find_single_impl_abstractions(&ext, text, m_txt, rel, cf, strict_craft) {
                            if added.is_some_and(|a| !a.contains(&sl) && prior_syms.is_some_and(|p| p.contains(&iname))) {
                                continue;
                            }
                            findings.push(Finding {
                                rule_id: "SINGLE_IMPL_ABSTRACTION",
                                severity: craft_sev,
                                file: Some(rel.to_string()),
                                line: sl,
                                message: format!("{rel}:{sl} ({iname} -> {impl_name})"),
                            });
                        }
                        frag_fns = find_fragmented_fns(&ext, text, m_txt, rel, au);
                    }
                }
            } else if matches!(ext.as_str(), "c" | "cc" | "cpp" | "h" | "hpp") && non_test {
                if let Some(au) = all_users.get("cpp") {
                    frag_fns = find_fragmented_fns(&ext, text, m_txt, rel, au);
                }
            }

            if frag_fns.len() >= 4
                && added.is_none_or(|a| frag_fns.iter().any(|(_, s, e)| (*s..=*e).any(|l| a.contains(&l))))
            {
                let sample: Vec<&str> = frag_fns.iter().take(3).map(|(n, _, _)| n.as_str()).collect();
                let first_line = frag_fns[0].1;
                findings.push(Finding {
                    rule_id: "FRAGMENTED_TINY_HELPERS",
                    severity: craft_sev,
                    file: Some(rel.to_string()),
                    line: first_line,
                    message: format!("{rel}:{first_line} ({} single-caller <=7-line private helpers: {})", frag_fns.len(), sample.join(", ")),
                });
            }
        }
    } else if DOC_EXTS.contains(&ext.as_str()) {
        let prose_only = strip_markdown_code(text);
        let mut run_len = 0usize;
        let mut max_run = 0usize;
        let mut max_start = 1usize;
        let mut cur_start = 1usize;
        for (idx, ln) in prose_only.lines().enumerate() {
            let t = ln.trim_start();
            let is_bullet = (t.starts_with("- **") || t.starts_with("* **"))
                && t.get(4..).is_some_and(|r| r.contains(":**"));
            if is_bullet {
                if run_len == 0 { cur_start = idx + 1; }
                run_len += 1;
                if run_len > max_run {
                    max_run = run_len;
                    max_start = cur_start;
                }
            } else {
                run_len = 0;
            }
        }
        if max_run >= 4 {
            findings.push(Finding {
                rule_id: "BOLD_BULLET_WALL",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: max_start,
                message: format!("{rel}:{max_start} ({max_run} consecutive bold bullets)"),
            });
        }
        let chat_leftovers = [
            "Great question!", "I hope this helps", "Let me know if you'd like",
            "Let me know if you would like", "Certainly!",
        ];
        if let Some(hit) = chat_leftovers.iter().find(|p| prose_only.contains(**p)) {
            findings.push(Finding {
                rule_id: "CHAT_LEFTOVER",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: 1,
                message: format!("{rel} ({hit})"),
            });
        }
        if let Some(lno) = has_emoji_char(&prose_only) {
            findings.push(Finding {
                rule_id: "EMOJI_LEAK",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: lno,
                message: format!("{rel}:{lno}"),
            });
        }
        let prose_low = prose_only.to_ascii_lowercase();
        let mut found_w = BTreeSet::new();
        for w in WATCHWORDS {
            if contains_word_ci(&prose_low, w) {
                found_w.insert(*w);
            }
        }
        if found_w.len() >= 3 {
            let sample: Vec<&str> = found_w.into_iter().take(5).collect();
            findings.push(Finding {
                rule_id: "AI_WATCHWORD",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: 1,
                message: format!("{rel} ({})", sample.join(", ")),
            });
        }
        if let Some((lno, phrase)) = find_negated_contrast_bookend(&prose_only) {
            findings.push(Finding {
                rule_id: "NEGATED_CONTRAST_BOOKEND",
                severity: Severity::Warning,
                file: Some(rel.to_string()),
                line: lno,
                message: format!("{rel}:{lno} ({phrase})"),
            });
        }
    }

    findings
}

fn lang_family(ext: &str) -> Option<&'static str> {
    if ext == "py" { Some("py") }
    else if JS_TS_EXTS.contains(&ext) { Some("js_ts") }
    else if ext == "rs" { Some("rs") }
    else if ext == "go" { Some("go") }
    else if matches!(ext, "c" | "cc" | "cpp" | "h" | "hpp") { Some("cpp") }
    else { None }
}

fn resolve_since_rev(repo: &Path, since: &str) -> Option<String> {
    if since != "auto" {
        return Some(since.to_string());
    }
    for cand in ["@{upstream}", "origin/main", "origin/master"] {
        if let Some((0, out)) = run_cmd_capture("git", &["rev-parse", "--verify", "--quiet", cand], repo) {
            let trimmed = out.trim();
            if !trimmed.is_empty() {
                return Some(trimmed.to_string());
            }
        }
    }
    None
}

fn audit_git_repo(repo: &Path, allow_future: bool, since_rev: Option<&str>) -> Vec<Finding> {
    let mut findings = Vec::new();
    let fmt = "--format=%H%x1f%at%x1f%ct%x1f%ae%x1f%ce%x1f%G?%x1f%s%x1f%B%x1e";
    let resolved_since = since_rev.and_then(|s| resolve_since_rev(repo, s));
    let range_spec = resolved_since.as_deref().map(|r| format!("{r}..HEAD"));
    let incremental = range_spec.is_some();
    let (log_res, stat_res, reflog_res, fsck_res) = thread::scope(|s| {
        let range_ref = range_spec.as_deref();
        let h_log = s.spawn(move || {
            if let Some(rng) = range_ref {
                run_cmd_capture("git", &["log", "--reverse", fmt, rng], repo)
            } else {
                run_cmd_capture("git", &["log", "--reverse", fmt], repo)
            }
        });
        let h_stat = s.spawn(move || {
            if let Some(rng) = range_ref {
                run_cmd_capture("git", &["log", "--shortstat", "--format=format:COMMIT", rng], repo)
            } else {
                run_cmd_capture("git", &["log", "--shortstat", "--format=format:COMMIT"], repo)
            }
        });
        let h_reflog = s.spawn(move || {
            if incremental {
                None
            } else {
                run_cmd_capture("git", &["reflog", "--all"], repo)
            }
        });
        let h_fsck = s.spawn(move || {
            if incremental {
                None
            } else {
                run_cmd_capture("git", &["fsck", "--full", "--no-reflogs", "--unreachable"], repo)
            }
        });
        (
            h_log.join().ok().flatten(),
            h_stat.join().ok().flatten(),
            h_reflog.join().ok().flatten(),
            h_fsck.join().ok().flatten(),
        )
    });

    let Some((0, raw)) = log_res else {
        let msg = if let Some(ref rng) = range_spec {
            format!("failed to read git log for range {rng} in {}", repo.display())
        } else {
            format!("{} is not a valid git repository", repo.display())
        };
        findings.push(Finding {
            rule_id: "GIT_LOG_FAILED",
            severity: Severity::Error,
            file: None,
            line: 1,
            message: msg,
        });
        return findings;
    };

    let records: Vec<&str> = raw.split('\x1e').map(|r| r.trim_matches('\n')).filter(|r| !r.trim().is_empty()).collect();
    if records.is_empty() {
        if incremental {
            return findings;
        }
        findings.push(Finding {
            rule_id: "NO_COMMITS",
            severity: Severity::Error,
            file: None,
            line: 1,
            message: "repository has no commits".to_string(),
        });
        return findings;
    }

    let now = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs() as i64).unwrap_or(0) + 300;
    let mut author_times = Vec::with_capacity(records.len());
    let mut commit_times = Vec::with_capacity(records.len());
    let mut sig_states = HashSet::new();
    let mut zero_sec_count = 0usize;
    let mut cliche_count = 0usize;

    for rec in &records {
        let parts: Vec<&str> = rec.split('\x1f').collect();
        if parts.len() < 8 {
            continue;
        }
        let (sha, at_s, ct_s, ae, ce, sig, subj, body) = (parts[0], parts[1], parts[2], parts[3], parts[4], parts[5], parts[6], parts[7]);
        let (Ok(at), Ok(ct)) = (at_s.trim().parse::<i64>(), ct_s.trim().parse::<i64>()) else {
            continue;
        };
        let short_sha = &sha[..sha.len().min(8)];
        author_times.push(at);
        commit_times.push(ct);
        sig_states.insert(sig.to_string());

        if at.rem_euclid(60) == 0 {
            zero_sec_count += 1;
        }
        if ct < at {
            findings.push(Finding {
                rule_id: "COMMIT_TIME_INVERSION",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: format!("{short_sha} committer({ct}) < author({at})"),
            });
        }
        if !allow_future && (at > now || ct > now) {
            findings.push(Finding {
                rule_id: "FUTURE_TIMESTAMP",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: format!("{short_sha} timestamp is in the future"),
            });
        }
        if (ct - at).abs() > 86400 {
            findings.push(Finding {
                rule_id: "AUTHOR_COMMITTER_GAP",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: format!("{short_sha} delta={}s", ct - at),
            });
        }
        if ae != ce && !ce.eq_ignore_ascii_case("noreply@github.com") {
            findings.push(Finding {
                rule_id: "EMAIL_MISMATCH",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: format!("{short_sha} {ae} != {ce}"),
            });
        }
        if body.contains('\u{2014}') {
            findings.push(Finding {
                rule_id: "EM_DASH_IN_MSG",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: short_sha.to_string(),
            });
        }
        if has_curly_quote(body).is_some() {
            findings.push(Finding {
                rule_id: "CURLY_QUOTE_IN_MSG",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: short_sha.to_string(),
            });
        }
        if has_emoji_char(body).is_some() {
            findings.push(Finding {
                rule_id: "EMOJI_IN_MSG",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: short_sha.to_string(),
            });
        }
        if contains_ai_trailer(body).is_some() {
            findings.push(Finding {
                rule_id: "AI_TRAILER_IN_MSG",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: short_sha.to_string(),
            });
        }
        let subj_low = subj.to_ascii_lowercase();
        if COMMIT_CLICHE_WORDS.iter().any(|w| contains_word_ci(&subj_low, w))
            || subj_low.contains("initial implementation of")
        {
            cliche_count += 1;
        }
    }

    for i in 1..commit_times.len() {
        if commit_times[i] < commit_times[i - 1] {
            findings.push(Finding {
                rule_id: "NON_MONOTONIC_COMMITTER",
                severity: Severity::Warning,
                file: None,
                line: 1,
                message: format!("commit index {i} earlier than parent"),
            });
            break;
        }
    }

    let n = author_times.len();
    if n > 10 && (zero_sec_count as f64 / n as f64) > 0.15 {
        findings.push(Finding {
            rule_id: "MINUTE_BOUNDARY_CLUSTER",
            severity: Severity::Error,
            file: None,
            line: 1,
            message: format!("{zero_sec_count}/{n} at :00s"),
        });
    }
    let unique_at: HashSet<i64> = author_times.iter().copied().collect();
    if unique_at.len() < n {
        findings.push(Finding {
            rule_id: "DUPLICATE_TIMESTAMPS",
            severity: Severity::Error,
            file: None,
            line: 1,
            message: "two or more commits share the exact same second".to_string(),
        });
    }
    if n >= 8 {
        let deltas: Vec<f64> = author_times.windows(2).filter(|w| w[1] > w[0]).map(|w| (w[1] - w[0]) as f64).collect();
        if deltas.len() >= 6 {
            let mean = deltas.iter().sum::<f64>() / deltas.len() as f64;
            if mean > 0.0 {
                let var = deltas.iter().map(|d| (d - mean).powi(2)).sum::<f64>() / deltas.len() as f64;
                let cv = var.sqrt() / mean;
                if cv < 0.25 {
                    findings.push(Finding {
                        rule_id: "UNIFORM_INTERVALS",
                        severity: Severity::Error,
                        file: None,
                        line: 1,
                        message: format!("commit gap CV={cv:.2} looks synthetic"),
                    });
                }
            }
        }
    }
    if sig_states.contains("G") && sig_states.contains("N") {
        findings.push(Finding {
            rule_id: "UNSIGNED_IN_SIGNED_HISTORY",
            severity: Severity::Error,
            file: None,
            line: 1,
            message: "mixed signed and unsigned commits".to_string(),
        });
    }
    if cliche_count >= 2 || (n >= 5 && (cliche_count as f64 / n as f64) > 0.2) {
        findings.push(Finding {
            rule_id: "COMMIT_MSG_CLICHE",
            severity: Severity::Warning,
            file: None,
            line: 1,
            message: format!("{cliche_count}/{n} subjects contain synthetic phrasing"),
        });
    }

    if n >= 10 {
        if let Some((_, stat_raw)) = stat_res {
            let mut sizes = Vec::new();
            let mut cur = 0usize;
            let mut seen = false;
            for ln in stat_raw.lines() {
                if ln == "COMMIT" {
                    if seen { sizes.push(cur); }
                    cur = 0;
                    seen = true;
                    continue;
                }
                cur += parse_shortstat_line(ln);
            }
            if seen { sizes.push(cur); }
            let nonzero: Vec<f64> = sizes.into_iter().filter(|&v| v > 0).map(|v| v as f64).collect();
            if nonzero.len() >= 8 {
                let mean = nonzero.iter().sum::<f64>() / nonzero.len() as f64;
                if mean > 0.0 {
                    let var = nonzero.iter().map(|d| (d - mean).powi(2)).sum::<f64>() / nonzero.len() as f64;
                    if (var.sqrt() / mean) < 0.20 {
                        findings.push(Finding {
                            rule_id: "COMMIT_SIZE_UNIFORMITY",
                            severity: Severity::Warning,
                            file: None,
                            line: 1,
                            message: "diff sizes lack natural small/large variance".to_string(),
                        });
                    }
                }
            }
        }
    }
    if let Some((_, reflog)) = reflog_res {
        let rlow = reflog.to_ascii_lowercase();
        if ["rebase", "reset", "amend", "filter-branch"].iter().any(|kw| rlow.contains(kw)) {
            findings.push(Finding {
                rule_id: "REFLOG_REWRITE_RESIDUE",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: "history-rewrite operations visible in reflog".to_string(),
            });
        }
    }
    if let Some((_, fsck)) = fsck_res {
        if fsck.contains("unreachable commit") {
            findings.push(Finding {
                rule_id: "UNREACHABLE_OBJECTS",
                severity: Severity::Error,
                file: None,
                line: 1,
                message: "orphaned commits present in object store".to_string(),
            });
        }
    }

    // C6: Go pseudo-version dependency timestamp causality against introducing commit.
    let go_mod_path = repo.join("go.mod");
    if let Ok(go_mod) = fs::read_to_string(&go_mod_path) {
        let mut seen_tokens = HashSet::new();
        for (token, dep_epoch) in extract_go_pseudo_versions(&go_mod) {
            if !seen_tokens.insert(token.clone()) {
                continue;
            }
            let first_ct = run_cmd_capture(
                "git",
                &["log", "-S", &token, "--reverse", "--format=%ct", "--", "go.mod"],
                repo,
            )
            .and_then(|(rc, out)| {
                if rc == 0 {
                    out.lines().next().and_then(|l| l.trim().parse::<i64>().ok())
                } else {
                    None
                }
            });
            if let Some(commit_epoch) = first_ct {
                if commit_epoch + 60 < dep_epoch {
                    findings.push(Finding {
                        rule_id: "DEP_TIMESTAMP_PARADOX",
                        severity: Severity::Error,
                        file: Some("go.mod".to_string()),
                        line: 1,
                        message: format!(
                            "pseudo-version {token} (epoch {dep_epoch}) postdates introducing commit ({commit_epoch})"
                        ),
                    });
                }
            }
        }
    }

    // Warn when local HEAD and upstream tracking ref have diverged (force-push orphans old objects until gc).
    if let Some((0, up_out)) = run_cmd_capture("git", &["rev-parse", "--verify", "-q", "@{u}"], repo) {
        if !up_out.trim().is_empty() {
            let up_is_anc = run_cmd_capture("git", &["merge-base", "--is-ancestor", "@{u}", "HEAD"], repo)
                .map(|(rc, _)| rc == 0)
                .unwrap_or(false);
            let head_is_anc = run_cmd_capture("git", &["merge-base", "--is-ancestor", "HEAD", "@{u}"], repo)
                .map(|(rc, _)| rc == 0)
                .unwrap_or(false);
            if !up_is_anc && !head_is_anc {
                findings.push(Finding {
                    rule_id: "REMOTE_REF_DIVERGENCE",
                    severity: Severity::Warning,
                    file: None,
                    line: 1,
                    message: "HEAD diverged from @{u}; run git reflog expire and git gc --prune=now after force-push".to_string(),
                });
            }
        }
    }

    findings
}

fn extract_go_pseudo_versions(go_mod: &str) -> Vec<(String, i64)> {
    let mut out = Vec::new();
    for line in go_mod.lines() {
        let code = line.split("//").next().unwrap_or("").trim();
        for tok in code.split_whitespace() {
            let bytes = tok.as_bytes();
            if bytes.len() < 28 {
                continue;
            }
            for start in 0..=bytes.len().saturating_sub(28) {
                // Match all three Go pseudo-version forms:
                // v0.0.0-yyyymmddhhmmss-rev, vX.Y.Z-0.yyyymmddhhmmss-rev, vX.Y.Z-pre.0.yyyymmddhhmmss-rev
                if !matches!(bytes[start], b'-' | b'.') || bytes[start + 15] != b'-' {
                    continue;
                }
                let ts_slice = &bytes[start + 1..start + 15];
                let rev_slice = &bytes[start + 16..];
                if !ts_slice.iter().all(|b| b.is_ascii_digit()) {
                    continue;
                }
                let hex_len = rev_slice.iter().take_while(|b| b.is_ascii_hexdigit()).count();
                if hex_len < 12 {
                    continue;
                }
                let ts_str = match std::str::from_utf8(ts_slice) {
                    Ok(s) => s,
                    Err(_) => continue,
                };
                let (Ok(y), Ok(m), Ok(d), Ok(hh), Ok(mm), Ok(ss)) = (
                    ts_str[0..4].parse::<i64>(),
                    ts_str[4..6].parse::<i64>(),
                    ts_str[6..8].parse::<i64>(),
                    ts_str[8..10].parse::<i64>(),
                    ts_str[10..12].parse::<i64>(),
                    ts_str[12..14].parse::<i64>(),
                ) else {
                    continue;
                };
                if !(1..=12).contains(&m) || !(1..=31).contains(&d) || !(0..=23).contains(&hh) || !(0..=59).contains(&mm) || !(0..=59).contains(&ss) {
                    continue;
                }
                let epoch = days_from_civil(y, m, d) * 86400 + hh * 3600 + mm * 60 + ss;
                let end_idx = start + 16 + hex_len;
                out.push((tok[start + 1..end_idx].to_string(), epoch));
                break;
            }
        }
    }
    out
}

fn format_sarif(findings: &[Finding]) -> JsonVal {
    let mut rule_ids = BTreeSet::new();
    for f in findings {
        rule_ids.insert(f.rule_id);
    }
    let rules_arr: Vec<JsonVal> = rule_ids
        .into_iter()
        .map(|rid| {
            JsonVal::Obj(vec![
                ("id".to_string(), JsonVal::Str(rid.to_string())),
                ("shortDescription".to_string(), JsonVal::Obj(vec![("text".to_string(), JsonVal::Str(rid.to_string()))])),
            ])
        })
        .collect();

    let results_arr: Vec<JsonVal> = findings
        .iter()
        .map(|f| {
            let level = match f.severity {
                Severity::Error => "error",
                Severity::Warning => "warning",
            };
            let uri = f.file.as_deref().unwrap_or(".git");
            JsonVal::Obj(vec![
                ("ruleId".to_string(), JsonVal::Str(f.rule_id.to_string())),
                ("level".to_string(), JsonVal::Str(level.to_string())),
                ("message".to_string(), JsonVal::Obj(vec![("text".to_string(), JsonVal::Str(f.formatted()))])),
                (
                    "locations".to_string(),
                    JsonVal::Arr(vec![JsonVal::Obj(vec![(
                        "physicalLocation".to_string(),
                        JsonVal::Obj(vec![
                            ("artifactLocation".to_string(), JsonVal::Obj(vec![("uri".to_string(), JsonVal::Str(uri.to_string()))])),
                            (
                                "region".to_string(),
                                JsonVal::Obj(vec![
                                    ("startLine".to_string(), JsonVal::Int(f.line.max(1) as i64)),
                                    ("startColumn".to_string(), JsonVal::Int(1)),
                                ]),
                            ),
                        ]),
                    )])]),
                ),
            ])
        })
        .collect();

    JsonVal::Obj(vec![
        ("$schema".to_string(), JsonVal::Str("https://json.schemastore.org/sarif-2.1.0.json".to_string())),
        ("version".to_string(), JsonVal::Str("2.1.0".to_string())),
        (
            "runs".to_string(),
            JsonVal::Arr(vec![JsonVal::Obj(vec![
                (
                    "tool".to_string(),
                    JsonVal::Obj(vec![(
                        "driver".to_string(),
                        JsonVal::Obj(vec![
                            ("name".to_string(), JsonVal::Str("forensic_audit".to_string())),
                            ("informationUri".to_string(), JsonVal::Str("https://github.com/Honkware".to_string())),
                            ("rules".to_string(), JsonVal::Arr(rules_arr)),
                        ]),
                    )]),
                ),
                ("results".to_string(), JsonVal::Arr(results_arr)),
            ])]),
        ),
    ])
}

fn cmd_audit(args: &[String]) -> i32 {
    let mut repo_arg = ".".to_string();
    let mut skip_git = false;
    let mut strict = false;
    let mut strict_craft = false;
    let mut base_rev: Option<String> = None;
    let mut since_rev: Option<String> = None;
    let mut all_files = false;
    let mut allow_future = false;
    let mut ignore_prefixes: Vec<String> = Vec::new();
    let mut format = "text".to_string();

    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                println!(
                    "usage: forensic_audit [--repo DIR] [--strict] [--strict-craft] [--base REV] [--since REV|auto] [--skip-git] [--all-files] [--allow-future] [--ignore PFX] [--format text|json|sarif]"
                );
                return 0;
            }
            "--repo" if i + 1 < args.len() => { repo_arg = args[i + 1].clone(); i += 2; }
            "--skip-git" => { skip_git = true; i += 1; }
            "--strict" => { strict = true; i += 1; }
            "--strict-craft" => { strict_craft = true; i += 1; }
            "--base" if i + 1 < args.len() => { base_rev = Some(args[i + 1].clone()); i += 2; }
            "--since" if i + 1 < args.len() => { since_rev = Some(args[i + 1].clone()); i += 2; }
            "--all-files" => { all_files = true; i += 1; }
            "--allow-future" => { allow_future = true; i += 1; }
            "--ignore" if i + 1 < args.len() => { ignore_prefixes.push(args[i + 1].clone()); i += 2; }
            "--json" => { format = "json".to_string(); i += 1; }
            "--format" if i + 1 < args.len() => { format = args[i + 1].to_ascii_lowercase(); i += 2; }
            other => {
                if let Some(v) = other.strip_prefix("--repo=") { repo_arg = v.to_string(); }
                else if let Some(v) = other.strip_prefix("--base=") { base_rev = Some(v.to_string()); }
                else if let Some(v) = other.strip_prefix("--since=") { since_rev = Some(v.to_string()); }
                else if let Some(v) = other.strip_prefix("--ignore=") { ignore_prefixes.push(v.to_string()); }
                else if let Some(v) = other.strip_prefix("--format=") { format = v.to_ascii_lowercase(); }
                else if !other.starts_with('-') { repo_arg = other.to_string(); }
                else {
                    eprintln!("error: unknown argument: {other}");
                    return 2;
                }
                i += 1;
            }
        }
    }

    if !matches!(format.as_str(), "text" | "json" | "sarif") {
        eprintln!("error: invalid --format '{format}'; expected text, json, or sarif");
        return 2;
    }

    let root = fs::canonicalize(&repo_arg).unwrap_or_else(|_| PathBuf::from(&repo_arg));
    let root_ref = &root;
    let (mut findings, git_findings) = thread::scope(|outer| {
        let since_ref = since_rev.as_deref();
        let h_git = if !skip_git {
            Some(outer.spawn(move || audit_git_repo(root_ref, allow_future, since_ref)))
        } else {
            None
        };

        let git_present = !skip_git
            && (root.join(".git").exists()
                || matches!(run_cmd_capture("git", &["rev-parse", "--git-dir"], &root), Some((0, _))));
        let raw_files = discover_files(&root, true);
        let files: Vec<(String, PathBuf)> = raw_files
            .into_iter()
            .filter(|(rel, _)| !ignore_prefixes.iter().any(|pfx| rel.starts_with(pfx)))
            .collect();

        let scope = build_craft_scope(&root, &files, git_present, base_rev.as_deref(), all_files, strict_craft);

        struct LoadedFile {
            rel: String,
            path: PathBuf,
            text: String,
            ext: String,
            masked: Option<String>,
            comments: Option<Vec<(usize, String)>>,
            idents: Vec<String>,
        }

        let load_idx = AtomicUsize::new(0);
        let loaded: Vec<LoadedFile> = thread::scope(|s| {
            let threads = worker_threads(files.len());
            let files_ref = &files;
            let idx_ref = &load_idx;
            let mut handles = Vec::with_capacity(threads);
            for _ in 0..threads {
                handles.push(s.spawn(move || {
                    let mut local = Vec::new();
                    loop {
                        let k = idx_ref.fetch_add(1, Ordering::Relaxed);
                        if k >= files_ref.len() { break; }
                        let (rel, path) = &files_ref[k];
                        let Ok(text) = fs::read_to_string(path) else { continue; };
                        let ext = ext_lower(path);
                        let (comments, masked, idents) = if is_code_ext(&ext) {
                            let (c, m) = extract_comments_and_masked(&text, &ext);
                            let ids = if lang_family(&ext).is_some() && !is_test_file(rel) {
                                let src_ids = if ext == "py" {
                                    text.as_str()
                                } else if ext == "rs" {
                                    truncate_rust_cfg_test(&m)
                                } else {
                                    &m
                                };
                                collect_idents_in_str(src_ids).into_keys().collect()
                            } else {
                                Vec::new()
                            };
                            (Some(c), Some(m), ids)
                        } else {
                            (None, None, Vec::new())
                        };
                        local.push(LoadedFile { rel: rel.clone(), path: path.clone(), text, ext, masked, comments, idents });
                    }
                    local
                }));
            }
            let mut out = Vec::with_capacity(files.len());
            for h in handles {
                if let Ok(part) = h.join() { out.extend(part); }
            }
            out.sort_by(|a, b| a.rel.cmp(&b.rel));
            out
        });

        let mut cross_users: HashMap<&'static str, HashMap<String, HashSet<String>>> = HashMap::new();
        let mut all_users: HashMap<&'static str, HashMap<String, HashSet<String>>> = HashMap::new();
        for fam in ["py", "js_ts", "rs", "go", "cpp"] {
            cross_users.insert(fam, HashMap::new());
            all_users.insert(fam, HashMap::new());
        }
        for lf in &loaded {
            let Some(fam) = lang_family(&lf.ext) else { continue; };
            if lf.idents.is_empty() { continue; }
            let is_go = lf.ext == "go";
            let au = all_users.get_mut(fam).unwrap();
            let cu = cross_users.get_mut(fam).unwrap();
            for ident in &lf.idents {
                au.entry(ident.clone()).or_default().insert(lf.rel.clone());
                if ident.as_bytes().first().is_some_and(|b| b.is_ascii_uppercase()) || (is_go && ident.len() >= 3) {
                    cu.entry(ident.clone()).or_default().insert(lf.rel.clone());
                }
            }
        }

        let audit_idx = AtomicUsize::new(0);
        let ff = thread::scope(|s| {
            let threads = worker_threads(loaded.len());
            let loaded_ref = &loaded;
            let scope_ref = &scope;
            let cu_ref = &cross_users;
            let au_ref = &all_users;
            let idx_ref = &audit_idx;
            let mut handles = Vec::with_capacity(threads);
            for _ in 0..threads {
                handles.push(s.spawn(move || {
                    let mut local = Vec::new();
                    loop {
                        let k = idx_ref.fetch_add(1, Ordering::Relaxed);
                        if k >= loaded_ref.len() { break; }
                        let lf = &loaded_ref[k];
                        local.extend(audit_single_file(
                            &lf.rel,
                            &lf.path,
                            &lf.text,
                            lf.masked.as_deref(),
                            lf.comments.as_deref(),
                            scope_ref,
                            cu_ref,
                            au_ref,
                            strict_craft,
                        ));
                    }
                    local
                }));
            }
            let mut out = Vec::new();
            for h in handles {
                if let Ok(part) = h.join() { out.extend(part); }
            }
            out
        });
        let gf = h_git.and_then(|h| h.join().ok()).unwrap_or_default();
        (ff, gf)
    });

    findings.extend(git_findings);
    findings.sort_by(|a, b| a.file.cmp(&b.file).then_with(|| a.line.cmp(&b.line)).then_with(|| a.rule_id.cmp(b.rule_id)));

    let errs: Vec<&Finding> = findings.iter().filter(|f| f.severity == Severity::Error).collect();
    let warns: Vec<&Finding> = findings.iter().filter(|f| f.severity == Severity::Warning).collect();

    if format == "sarif" {
        let sarif = format_sarif(&findings);
        let mut buf = String::new();
        sarif.write_pretty(&mut buf, 0);
        write_stdout_line(&buf);
    } else if format == "json" {
        let obj = JsonVal::Obj(vec![
            ("errors".to_string(), JsonVal::Arr(errs.iter().map(|f| JsonVal::Str(f.formatted())).collect())),
            ("warnings".to_string(), JsonVal::Arr(warns.iter().map(|f| JsonVal::Str(f.formatted())).collect())),
        ]);
        let mut buf = String::new();
        obj.write_pretty(&mut buf, 0);
        write_stdout_line(&buf);
    } else {
        for e in &errs {
            println!("ERROR: {}", e.formatted());
        }
        for w in &warns {
            println!("WARN: {}", w.formatted());
        }
        if errs.is_empty() && warns.is_empty() {
            println!("OK: zero style or forensic findings");
        } else if errs.is_empty() {
            println!("OK (with {} style warnings)", warns.len());
        }
    }

    if !errs.is_empty() || (strict && !warns.is_empty()) { 1 } else { 0 }
}

// Schedule Subcommand (Hawkes + Circadian + TZif)

struct SplitMix64(u64);

impl SplitMix64 {
    fn next_u64(&mut self) -> u64 {
        self.0 = self.0.wrapping_add(0x9e3779b97f4a7c15);
        let mut z = self.0;
        z = (z ^ (z >> 30)).wrapping_mul(0xbf58476d1ce4e5b9);
        z = (z ^ (z >> 27)).wrapping_mul(0x94d049bb133111eb);
        z ^ (z >> 31)
    }

    fn next_f64(&mut self) -> f64 {
        let v = self.next_u64() >> 11;
        (v as f64) * (1.0 / ((1u64 << 53) as f64))
    }

    fn expovariate(&mut self, rate: f64) -> f64 {
        let u = (1.0 - self.next_f64()).max(1e-12);
        -u.ln() / rate
    }

    fn range_usize(&mut self, len: usize) -> usize {
        (self.next_u64() as usize) % len
    }

    fn range_i64(&mut self, lo: i64, hi: i64) -> i64 {
        if hi <= lo { return lo; }
        let span = (hi - lo + 1) as u64;
        lo + (self.next_u64() % span) as i64
    }
}

struct TzResolver {
    transitions: Vec<(i64, i32)>,
    default_offset: i32,
}

impl TzResolver {
    fn load(spec: &str) -> Result<Self, String> {
        let s = spec.trim();
        if s.eq_ignore_ascii_case("UTC") || s.eq_ignore_ascii_case("GMT") || s == "Z" {
            return Ok(Self { transitions: Vec::new(), default_offset: 0 });
        }
        if let Some(off) = parse_offset_secs(s) {
            return Ok(Self { transitions: Vec::new(), default_offset: off });
        }
        let path = Path::new("/usr/share/zoneinfo").join(s);
        let data = fs::read(&path).map_err(|_| format!("unknown timezone '{s}'"))?;
        parse_tzif(&data).ok_or_else(|| format!("invalid TZif data for '{s}'"))
    }

    fn offset_for_utc(&self, utc_sec: i64) -> i32 {
        if self.transitions.is_empty() {
            return self.default_offset;
        }
        let idx = self.transitions.partition_point(|&(t, _)| t <= utc_sec);
        if idx == 0 { self.default_offset } else { self.transitions[idx - 1].1 }
    }

    fn local_to_utc(&self, local_sec: i64) -> i64 {
        let approx = self.offset_for_utc(local_sec);
        let refined = self.offset_for_utc(local_sec - approx as i64);
        local_sec - refined as i64
    }
}

fn parse_offset_secs(s: &str) -> Option<i32> {
    if !s.starts_with('+') && !s.starts_with('-') {
        return None;
    }
    let sign = if s.starts_with('-') { -1 } else { 1 };
    let digits: String = s[1..].chars().filter(|c| *c != ':').collect();
    if digits.len() != 4 || !digits.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    let hh: i32 = digits[..2].parse().ok()?;
    let mm: i32 = digits[2..].parse().ok()?;
    if hh > 23 || mm > 59 {
        return None;
    }
    Some(sign * (hh * 3600 + mm * 60))
}

fn parse_tzif(data: &[u8]) -> Option<TzResolver> {
    if data.len() < 44 || &data[..4] != b"TZif" {
        return None;
    }
    let ver = data[4];
    let rd_u32 = |off: usize| -> u32 {
        u32::from_be_bytes([data[off], data[off + 1], data[off + 2], data[off + 3]])
    };
    let rd_i32 = |off: usize| -> i32 {
        i32::from_be_bytes([data[off], data[off + 1], data[off + 2], data[off + 3]])
    };
    let rd_i64 = |off: usize| -> i64 {
        i64::from_be_bytes([
            data[off], data[off + 1], data[off + 2], data[off + 3],
            data[off + 4], data[off + 5], data[off + 6], data[off + 7],
        ])
    };

    let (is_64, hdr_off) = if ver == b'2' || ver == b'3' {
        let ttisut = rd_u32(20) as usize;
        let ttisstd = rd_u32(24) as usize;
        let leap = rd_u32(28) as usize;
        let timecnt = rd_u32(32) as usize;
        let typecnt = rd_u32(36) as usize;
        let charcnt = rd_u32(40) as usize;
        let v1_len = timecnt * 4 + timecnt + typecnt * 6 + charcnt + leap * 8 + ttisstd + ttisut;
        (true, 44 + v1_len)
    } else {
        (false, 0)
    };
    if hdr_off + 44 > data.len() || &data[hdr_off..hdr_off + 4] != b"TZif" {
        return None;
    }
    let timecnt = rd_u32(hdr_off + 32) as usize;
    let typecnt = rd_u32(hdr_off + 36) as usize;
    let tsize = if is_64 { 8 } else { 4 };
    let times_off = hdr_off + 44;
    let idxs_off = times_off + timecnt * tsize;
    let types_off = idxs_off + timecnt;
    if types_off + typecnt * 6 > data.len() || typecnt == 0 {
        return None;
    }
    let mut offsets = Vec::with_capacity(typecnt);
    for i in 0..typecnt {
        offsets.push(rd_i32(types_off + i * 6));
    }
    let mut transitions = Vec::with_capacity(timecnt);
    for i in 0..timecnt {
        let ts = if is_64 { rd_i64(times_off + i * 8) } else { rd_i32(times_off + i * 4) as i64 };
        let tidx = data[idxs_off + i] as usize;
        let off = *offsets.get(tidx).unwrap_or(&offsets[0]);
        transitions.push((ts, off));
    }
    Some(TzResolver { transitions, default_offset: offsets[0] })
}

// Howard Hinnant's civil calendar conversions (days relative to 1970-01-01).
fn days_from_civil(y: i64, m: i64, d: i64) -> i64 {
    let y = y - if m <= 2 { 1 } else { 0 };
    let era = y.div_euclid(400);
    let yoe = y - era * 400;
    let doy = (153 * (m + if m > 2 { -3 } else { 9 }) + 2) / 5 + d - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    era * 146097 + doe - 719468
}

fn civil_from_days(z: i64) -> (i64, i64, i64) {
    let z = z + 719468;
    let era = z.div_euclid(146097);
    let doe = z - era * 146097;
    let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = mp + if mp < 10 { 3 } else { -9 };
    (y + if m <= 2 { 1 } else { 0 }, m, d)
}

fn utc_local_fields(utc_sec: i64, tz: &TzResolver) -> (i64, i64, i64, usize, usize, usize, usize, i32) {
    let off = tz.offset_for_utc(utc_sec);
    let local = utc_sec + off as i64;
    let days = local.div_euclid(86400);
    let sod = local.rem_euclid(86400) as usize;
    let (y, m, d) = civil_from_days(days);
    let hh = sod / 3600;
    let mm = (sod % 3600) / 60;
    let ss = sod % 60;
    // 1970-01-01 was Thursday (weekday Mon=0 .. Sun=6 -> 3)
    let wd = (days + 3).rem_euclid(7) as usize;
    (y, m, d, hh, mm, ss, wd, off)
}

fn format_iso_tz(utc_sec: i64, tz: &TzResolver) -> String {
    let (y, m, d, hh, mm, ss, _, off) = utc_local_fields(utc_sec, tz);
    let sign = if off < 0 { '-' } else { '+' };
    let abs_m = off.abs() / 60;
    format!("{y:04}-{m:02}-{d:02}T{hh:02}:{mm:02}:{ss:02}{sign}{:02}{:02}", abs_m / 60, abs_m % 60)
}

fn parse_iso_dt_utc(raw: &str, tz: &TzResolver) -> Result<i64, String> {
    let s = raw.trim();
    let (date_part, rest) = s.split_once(['T', 't', ' ']).unwrap_or((s, ""));
    let dp: Vec<&str> = date_part.split('-').collect();
    if dp.len() != 3 {
        return Err(format!("invalid date '{raw}'"));
    }
    let y: i64 = dp[0].parse().map_err(|_| format!("invalid year in '{raw}'"))?;
    let m: i64 = dp[1].parse().map_err(|_| format!("invalid month in '{raw}'"))?;
    let d: i64 = dp[2].parse().map_err(|_| format!("invalid day in '{raw}'"))?;
    let mut hh = 0i64;
    let mut mm = 0i64;
    let mut ss = 0i64;
    let mut explicit_off: Option<i32> = None;

    if !rest.is_empty() {
        let (tpart, tz_part) = if let Some(stripped) = rest.strip_suffix('Z') {
            (stripped, Some("Z"))
        } else if let Some(p) = rest.rfind(['+', '-']) {
            (&rest[..p], Some(&rest[p..]))
        } else {
            (rest, None)
        };
        let tp: Vec<&str> = tpart.split(':').collect();
        if tp.len() >= 2 {
            hh = tp[0].parse().map_err(|_| format!("invalid hour in '{raw}'"))?;
            mm = tp[1].parse().map_err(|_| format!("invalid minute in '{raw}'"))?;
            if tp.len() >= 3 {
                ss = tp[2].split('.').next().unwrap_or("0").parse().unwrap_or(0);
            }
        }
        if let Some(tzp) = tz_part {
            explicit_off = if tzp == "Z" { Some(0) } else { parse_offset_secs(tzp) };
        }
    }

    let wall_sec = days_from_civil(y, m, d) * 86400 + hh * 3600 + mm * 60 + ss;
    Ok(match explicit_off {
        Some(off) => wall_sec - off as i64,
        None => tz.local_to_utc(wall_sec),
    })
}

fn circadian_profile(name: &str) -> Option<([f64; 24], [f64; 7])> {
    match name {
        "office" => Some((
            [0.03,0.01,0.01,0.01,0.01,0.02,0.06,0.16,0.44,0.78,0.96,0.88,0.52,0.86,1.00,0.98,0.80,0.48,0.22,0.14,0.10,0.08,0.06,0.04],
            [0.92,1.00,0.96,0.94,0.84,0.24,0.20],
        )),
        "evening" => Some((
            [0.24,0.12,0.05,0.02,0.01,0.01,0.02,0.04,0.08,0.14,0.18,0.18,0.16,0.20,0.26,0.30,0.38,0.56,0.80,0.96,1.00,0.94,0.74,0.44],
            [0.72,0.76,0.80,0.78,0.74,1.00,0.95],
        )),
        "indie" => Some((
            [0.14,0.07,0.03,0.01,0.01,0.02,0.05,0.14,0.35,0.62,0.84,0.86,0.68,0.80,0.94,1.00,0.92,0.78,0.68,0.72,0.68,0.54,0.36,0.22],
            [0.90,0.94,0.96,0.92,0.88,0.84,0.78],
        )),
        "mixed" => Some((
            [0.08,0.04,0.02,0.01,0.01,0.02,0.06,0.15,0.38,0.65,0.82,0.78,0.52,0.74,0.88,0.86,0.74,0.58,0.52,0.62,0.68,0.58,0.36,0.18],
            [0.90,1.00,0.96,0.94,0.86,0.58,0.52],
        )),
        "sprint" => Some((
            [0.22,0.14,0.08,0.04,0.02,0.03,0.06,0.18,0.45,0.75,0.92,0.94,0.78,0.90,1.00,0.98,0.92,0.82,0.74,0.76,0.72,0.62,0.46,0.30],
            [0.95,1.00,1.00,0.98,0.96,0.88,0.85],
        )),
        _ => None,
    }
}

fn simulate_hawkes(
    start_ts: i64,
    total_sec: f64,
    base_rate: f64,
    tz: &TzResolver,
    hours: &[f64; 24],
    weekdays: &[f64; 7],
    rng: &mut SplitMix64,
) -> Vec<f64> {
    // Stationary subcritical branching (eta = 0.58, mean cluster ~2.4 commits, ~38 min intra-session scale).
    let beta = 1.0 / (38.0 * 60.0);
    let alpha = 0.58 * beta;
    let mut offsets: Vec<f64> = Vec::new();
    let mut t = 0.0;

    while t < total_sec {
        let mut exc = 0.0;
        for &prev in offsets.iter().rev() {
            let delta = t - prev;
            if delta > 21600.0 { break; }
            exc += alpha * (-beta * delta).exp();
        }
        let upper = base_rate + exc;
        if upper <= 0.0 { break; }
        t += rng.expovariate(upper);
        if t >= total_sec { break; }

        let cand_ts = start_ts + t.round() as i64;
        let (_, _, _, hh, _, _, wd, _) = utc_local_fields(cand_ts, tz);
        let mut exc_cand = 0.0;
        for &prev in offsets.iter().rev() {
            let delta = t - prev;
            if delta > 21600.0 { break; }
            exc_cand += alpha * (-beta * delta).exp();
        }
        let intensity = hours[hh] * weekdays[wd];
        let lam = base_rate * intensity + exc_cand * (0.25 + 0.75 * intensity);
        if rng.next_f64() <= (lam / upper).min(1.0) {
            offsets.push(t);
        }
    }
    offsets
}

fn trim_preserving_bursts(offsets: Vec<f64>, count: usize, rng: &mut SplitMix64) -> Vec<f64> {
    if offsets.len() <= count {
        return offsets;
    }
    let mut sessions: Vec<Vec<f64>> = Vec::new();
    for t in offsets {
        if sessions.last().is_none_or(|s| t - *s.last().unwrap_or(&0.0) > 14400.0) {
            sessions.push(vec![t]);
        } else if let Some(last) = sessions.last_mut() {
            last.push(t);
        }
    }
    let mut excess = sessions.iter().map(Vec::len).sum::<usize>() - count;
    while excess > 0 {
        let non_empty: Vec<usize> = sessions.iter().enumerate().filter(|(_, s)| !s.is_empty()).map(|(i, _)| i).collect();
        if non_empty.is_empty() { break; }
        let small: Vec<usize> = non_empty.iter().copied().filter(|&i| sessions[i].len() <= excess && sessions[i].len() <= 3).collect();
        if !small.is_empty() && excess >= 3 && rng.next_f64() < 0.65 {
            let pick = small[rng.range_usize(small.len())];
            excess -= sessions[pick].len();
            sessions[pick].clear();
        } else {
            let pick = non_empty[rng.range_usize(non_empty.len())];
            sessions[pick].pop();
            excess -= 1;
        }
    }
    let mut kept: Vec<f64> = sessions.into_iter().flatten().collect();
    kept.sort_by(|a, b| a.total_cmp(b));
    kept.truncate(count);
    kept
}

fn cmd_schedule(args: &[String]) -> i32 {
    let mut start_s = String::new();
    let mut end_s = String::new();
    let mut count: Option<usize> = None;
    let mut tz_s = "UTC".to_string();
    let mut profile_s = "office".to_string();
    let mut amend_rate: f64 = 0.0;
    let mut seed: Option<u64> = None;
    let mut after_repos: Vec<String> = Vec::new();

    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                println!(
                    "usage: schedule_gen --start YYYY-MM-DD --end YYYY-MM-DD --count N [--tz IANA_OR_OFFSET] [--profile office|evening|indie|mixed|sprint] [--amend-rate F] [--seed U64] [--after-repo PATH]..."
                );
                return 0;
            }
            "--start" if i + 1 < args.len() => { start_s = args[i + 1].clone(); i += 2; }
            "--end" if i + 1 < args.len() => { end_s = args[i + 1].clone(); i += 2; }
            "--count" if i + 1 < args.len() => { count = args[i + 1].parse().ok(); i += 2; }
            "--tz" if i + 1 < args.len() => { tz_s = args[i + 1].clone(); i += 2; }
            "--profile" if i + 1 < args.len() => { profile_s = args[i + 1].clone(); i += 2; }
            "--amend-rate" if i + 1 < args.len() => { amend_rate = args[i + 1].parse().unwrap_or(0.0); i += 2; }
            "--seed" if i + 1 < args.len() => { seed = args[i + 1].parse().ok(); i += 2; }
            "--after-repo" if i + 1 < args.len() => { after_repos.push(args[i + 1].clone()); i += 2; }
            other => {
                if let Some(v) = other.strip_prefix("--start=") { start_s = v.to_string(); }
                else if let Some(v) = other.strip_prefix("--end=") { end_s = v.to_string(); }
                else if let Some(v) = other.strip_prefix("--count=") { count = v.parse().ok(); }
                else if let Some(v) = other.strip_prefix("--tz=") { tz_s = v.to_string(); }
                else if let Some(v) = other.strip_prefix("--profile=") { profile_s = v.to_string(); }
                else if let Some(v) = other.strip_prefix("--amend-rate=") { amend_rate = v.parse().unwrap_or(0.0); }
                else if let Some(v) = other.strip_prefix("--seed=") { seed = v.parse().ok(); }
                else if let Some(v) = other.strip_prefix("--after-repo=") { after_repos.push(v.to_string()); }
                else {
                    eprintln!("error: unknown argument: {other}");
                    return 2;
                }
                i += 1;
            }
        }
    }

    let Some(target_count) = count.filter(|&c| c > 0) else {
        eprintln!("error: --count must be a positive integer");
        return 2;
    };
    if start_s.is_empty() || end_s.is_empty() {
        eprintln!("error: --start and --end are required");
        return 2;
    }
    let Some((hours, weekdays)) = circadian_profile(&profile_s) else {
        eprintln!("error: unknown profile '{profile_s}'; expected office, evening, indie, mixed, or sprint");
        return 2;
    };
    let tz = match TzResolver::load(&tz_s) {
        Ok(t) => t,
        Err(e) => { eprintln!("error: {e}"); return 2; }
    };
    let mut start_ts = match parse_iso_dt_utc(&start_s, &tz) {
        Ok(t) => t,
        Err(e) => { eprintln!("error: {e}"); return 2; }
    };
    let end_ts = match parse_iso_dt_utc(&end_s, &tz) {
        Ok(t) => t,
        Err(e) => { eprintln!("error: {e}"); return 2; }
    };
    for dep_repo in &after_repos {
        let Some((0, out)) = run_cmd_capture("git", &["log", "-1", "--format=%ct"], Path::new(dep_repo)) else {
            eprintln!("error: failed to read tip commit timestamp from --after-repo {dep_repo}");
            return 2;
        };
        let Ok(dep_tip) = out.trim().parse::<i64>() else {
            eprintln!("error: invalid commit timestamp from --after-repo {dep_repo}: {}", out.trim());
            return 2;
        };
        start_ts = start_ts.max(dep_tip + 300);
    }
    if start_ts >= end_ts {
        eprintln!("error: effective start timestamp ({start_ts}) must precede end timestamp ({end_ts})");
        return 2;
    }
    let total_sec = (end_ts - start_ts) as f64;
    if total_sec <= (target_count * 60) as f64 {
        eprintln!("error: time window too narrow for requested commit count");
        return 2;
    }

    let seed_val = seed.unwrap_or_else(|| {
        let nanos = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_nanos() as u64).unwrap_or(1);
        nanos ^ ((std::process::id() as u64).wrapping_mul(0x9e3779b97f4a7c15))
    });
    let mut rng = SplitMix64(seed_val);

    let mean_h = hours.iter().sum::<f64>() / 24.0;
    let mean_w = weekdays.iter().sum::<f64>() / 7.0;
    let mut rate = (target_count as f64 * 1.15 * 0.48) / (total_sec * (mean_h * mean_w).max(0.05));

    let mut best: Vec<f64> = Vec::new();
    for _ in 0..18 {
        let sim = simulate_hawkes(start_ts, total_sec, rate, &tz, &hours, &weekdays, &mut rng);
        let sim_len = sim.len();
        if sim_len >= target_count && sim_len <= ((target_count as f64 * 1.35) as usize + 3) {
            best = sim;
            break;
        }
        if best.is_empty() || sim_len.abs_diff(target_count) < best.len().abs_diff(target_count) {
            best = sim;
        }
        if sim_len < target_count { rate *= 1.35; } else { rate *= 0.78; }
    }

    let mut offsets = best;
    offsets.sort_by(|a, b| a.total_cmp(b));
    if offsets.len() > target_count {
        offsets = trim_preserving_bursts(offsets, target_count, &mut rng);
    }
    while offsets.len() < target_count {
        if !offsets.is_empty() && rng.next_f64() < 0.55 {
            let anchor = offsets[rng.range_usize(offsets.len())];
            let cand = anchor + 300.0 + rng.next_f64() * 3300.0;
            if cand >= 0.0 && cand < total_sec {
                offsets.push(cand);
                continue;
            }
        }
        let u = rng.next_f64() * total_sec;
        let cand_ts = start_ts + u.round() as i64;
        let (_, _, _, hh, _, _, wd, _) = utc_local_fields(cand_ts, &tz);
        if rng.next_f64() <= hours[hh] * weekdays[wd] {
            offsets.push(u);
        }
    }
    offsets.sort_by(|a, b| a.total_cmp(b));

    let mut raw_ts: Vec<i64> = offsets
        .iter()
        .map(|off| (start_ts + *off as i64).clamp(start_ts, end_ts))
        .collect();
    let min_gap = 45i64;
    for k in 1..raw_ts.len() {
        if raw_ts[k] < raw_ts[k - 1] + min_gap {
            raw_ts[k] = raw_ts[k - 1] + rng.range_i64(min_gap, min_gap + 120);
        }
    }
    if let Some(last) = raw_ts.last_mut() {
        if *last > end_ts {
            *last = end_ts;
            for k in (0..raw_ts.len().saturating_sub(1)).rev() {
                if raw_ts[k] > raw_ts[k + 1] - min_gap {
                    raw_ts[k] = raw_ts[k + 1] - min_gap;
                }
            }
        }
    }

    // Limit :00-second collisions to <= 5% while keeping monotonicity.
    let zero_idxs: Vec<usize> = raw_ts.iter().enumerate().filter(|(_, t)| *t % 60 == 0).map(|(k, _)| k).collect();
    let allowed_zeros = (raw_ts.len() * 5 / 100).max(1);
    for &idx in zero_idxs.iter().skip(allowed_zeros) {
        let lo = if idx > 0 { raw_ts[idx - 1] + 1 } else { start_ts };
        let hi = if idx + 1 < raw_ts.len() { raw_ts[idx + 1] - 1 } else { end_ts };
        if hi - lo >= 2 {
            let sign = if rng.next_u64() & 1 == 0 { -1 } else { 1 };
            let delta = sign * rng.range_i64(1, 19);
            let shifted = (raw_ts[idx] + delta).clamp(lo, hi);
            raw_ts[idx] = if shifted % 60 == 0 && shifted + 1 <= hi { shifted + 1 } else { shifted };
        }
    }

    let mut items = Vec::with_capacity(raw_ts.len());
    for (idx, &ts) in raw_ts.iter().enumerate() {
        let (_, _, _, hh, _, _, _, _) = utc_local_fields(ts, &tz);
        let night_fix = hh < 4;
        let mut commit_ts = ts;
        if amend_rate > 0.0 && rng.next_f64() < amend_rate {
            let next_bound = if idx + 1 < raw_ts.len() { raw_ts[idx + 1] - 1 } else { end_ts };
            let delta = rng.range_i64(25, 420);
            if ts + delta <= next_bound {
                commit_ts = ts + delta;
            }
        }
        let size_hint = if idx == 0 {
            "large"
        } else if night_fix {
            "small"
        } else {
            let r = rng.next_f64();
            if r < 0.72 { "small" } else if r < 0.92 { "medium" } else { "large" }
        };
        let mr = rng.next_f64();
        let msg_style = if mr < 0.56 { "what_why" } else if mr < 0.84 { "what" } else { "terse" };

        items.push(JsonVal::Obj(vec![
            ("index".to_string(), JsonVal::Int(idx as i64)),
            ("author_date".to_string(), JsonVal::Str(format_iso_tz(ts, &tz))),
            ("committer_date".to_string(), JsonVal::Str(format_iso_tz(commit_ts, &tz))),
            ("night_fix_slot".to_string(), JsonVal::Bool(night_fix)),
            ("size_hint".to_string(), JsonVal::Str(size_hint.to_string())),
            ("msg_style".to_string(), JsonVal::Str(msg_style.to_string())),
        ]));
    }

    let mut buf = String::new();
    JsonVal::Arr(items).write_pretty(&mut buf, 0);
    write_stdout_line(&buf);
    0
}

fn main() {
    let raw_args: Vec<String> = env::args().skip(1).collect();
    if raw_args.is_empty() || raw_args[0] == "-h" || raw_args[0] == "--help" {
        println!("usage: craft_core <calibrate|audit|schedule> [options]");
        return;
    }
    let sub = raw_args[0].as_str();
    let rest = &raw_args[1..];
    let code = match sub {
        "calibrate" => cmd_calibrate(rest),
        "audit" => cmd_audit(rest),
        "schedule" => cmd_schedule(rest),
        other => {
            eprintln!("error: unknown subcommand '{other}'; expected calibrate, audit, or schedule");
            2
        }
    };
    std::process::exit(code);
}
