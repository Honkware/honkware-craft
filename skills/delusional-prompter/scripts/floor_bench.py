#!/usr/bin/env python3
"""Physics-floor profiler, interleaved A/B benchmarker, LOC auditor, and round ledger.

Zero external dependencies (Python 3.11+ stdlib only).

Subcommands:
  roofline   Probe CPU/GPU/cache/memory hardware and compute analytical roofline floors.
  bench      Run oracle-gated, rusage-monitored single or interleaved A/B microbenchmarks.
  loc        Measure source vs test LOC and detect deleted tests against a git ref.
  report     Summarize JSONL benchmark rounds against baseline and physics floor targets.
"""
from __future__ import annotations

import argparse
import ctypes
import ctypes.util
import json
import math
import os
import platform
import random
import re
import resource
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

MAX_CAPTURE_BYTES = 256 * 1024
DEFAULT_EXTS = {
    ".c", ".cc", ".cpp", ".cu", ".cuh", ".go", ".h", ".hpp",
    ".js", ".jsx", ".mjs", ".mojo", ".py", ".rs", ".ts", ".tsx", ".zig",
}
SKIP_DIRS = {
    ".git", "target", "node_modules", "__pycache__", ".venv", "venv",
    "dist", "build", ".next", ".mypy_cache", ".pytest_cache", ".ruff_cache",
}
LOCK_NAMES = {
    "cargo.lock", "package-lock.json", "pnpm-lock.yaml", "yarn.lock",
    "bun.lock", "uv.lock", "poetry.lock", "pixi.lock",
}
TEST_DIR_NAMES = {"test", "tests", "__tests__", "spec", "specs"}

TEST_FN_PATTERNS = (
    re.compile(r"^\s*(?:async\s+)?def\s+test_[A-Za-z0-9_]+"),
    re.compile(r"^\s*#\[(?:tokio::|async_std::)?test(?:\s*\([^\)]*\))?\]"),
    re.compile(r"^\s*func\s+Test[A-Za-z0-9_]*\s*\("),
    re.compile(r"^\s*(?:it|test)(?:\.only|\.skip)?\s*\("),
)


def _read_text(path: Path) -> str | None:
    try:
        return path.read_text(encoding="utf-8", errors="replace")
    except OSError:
        return None


def _run_quick(cmd: list[str], cwd: Path | None = None, timeout: float = 4.0) -> str | None:
    try:
        res = subprocess.run(
            cmd,
            cwd=str(cwd) if cwd else None,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
            timeout=timeout,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return None
    if res.returncode != 0:
        return None
    return res.stdout.strip()


def _parse_size_kb(token: str) -> float | None:
    m = re.match(r"^\s*([0-9]+(?:\.[0-9]+)?)\s*([kKmMgGtT]?i?[bB]?)\s*$", token)
    if not m:
        return None
    val = float(m.group(1))
    unit = m.group(2).lower()
    if unit.startswith("g"):
        return val * 1024.0 * 1024.0
    if unit.startswith("m"):
        return val * 1024.0
    if unit.startswith("k") or unit == "":
        return val
    return val / 1024.0


def _probe_linux_caches() -> dict[str, float]:
    caches: dict[str, float] = {}
    base = Path("/sys/devices/system/cpu/cpu0/cache")
    if not base.is_dir():
        return caches
    for idx_dir in sorted(base.glob("index*")):
        lvl = _read_text(idx_dir / "level")
        ctype = _read_text(idx_dir / "type")
        size_s = _read_text(idx_dir / "size")
        if not (lvl and ctype and size_s):
            continue
        kb = _parse_size_kb(size_s)
        if kb is None:
            continue
        lvl_s = lvl.strip()
        ctype_s = ctype.strip().lower()
        key = f"l{lvl_s}_{'d' if ctype_s == 'data' else ('i' if ctype_s == 'instruction' else 'u')}_kb"
        caches[key] = kb
    return caches


def _probe_lscpu() -> dict[str, Any]:
    out = _run_quick(["lscpu"])
    if not out:
        return {}
    info: dict[str, Any] = {}
    for line in out.splitlines():
        if ":" not in line:
            continue
        k, v = [p.strip() for p in line.split(":", 1)]
        kl = k.lower()
        if kl == "model name" and "cpu_model" not in info:
            info["cpu_model"] = v
        elif kl == "cpu(s)":
            m = re.match(r"^(\d+)", v)
            if m:
                info["logical_cores"] = int(m.group(1))
        elif kl == "core(s) per socket":
            m = re.match(r"^(\d+)", v)
            if m:
                info["_cores_per_socket"] = int(m.group(1))
        elif kl == "socket(s)":
            m = re.match(r"^(\d+)", v)
            if m:
                info["_sockets"] = int(m.group(1))
        elif kl == "flags":
            info["flags"] = v.lower().split()
        elif kl in ("l1d cache", "l1d"):
            kb = _parse_size_kb(v.split("(")[0].strip())
            if kb is not None:
                info["l1d_kb"] = kb
        elif kl in ("l2 cache", "l2"):
            kb = _parse_size_kb(v.split("(")[0].strip())
            if kb is not None:
                info["l2_kb"] = kb
        elif kl in ("l3 cache", "l3"):
            kb = _parse_size_kb(v.split("(")[0].strip())
            if kb is not None:
                info["l3_kb"] = kb
        elif kl == "cpu max mhz":
            try:
                info["max_ghz"] = round(float(v.replace(",", ".")) / 1000.0, 3)
            except ValueError:
                pass
    if "_cores_per_socket" in info and "_sockets" in info:
        info["physical_cores"] = info.pop("_cores_per_socket") * info.pop("_sockets")
    else:
        info.pop("_cores_per_socket", None)
        info.pop("_sockets", None)
    return info


def _probe_hardware(threads_override: int | None = None) -> dict[str, Any]:
    hw: dict[str, Any] = {
        "os": platform.system().lower(),
        "arch": platform.machine().lower(),
        "logical_cores": os.cpu_count() or 1,
        "physical_cores": None,
        "cpu_model": platform.processor() or platform.machine(),
        "max_ghz": 3.0,
        "simd_flags": [],
        "caches_kb": {},
        "ram_gb": None,
        "gpus": [],
    }
    interesting_simd = ("avx512f", "avx2", "fma", "sse4_2", "neon", "asimd", "sve", "sve2")

    if hw["os"] == "linux":
        ls = _probe_lscpu()
        if "cpu_model" in ls:
            hw["cpu_model"] = ls["cpu_model"]
        if "logical_cores" in ls:
            hw["logical_cores"] = ls["logical_cores"]
        if "physical_cores" in ls:
            hw["physical_cores"] = ls["physical_cores"]
        if "max_ghz" in ls:
            hw["max_ghz"] = ls["max_ghz"]

        flags: list[str] = ls.get("flags", [])
        cpuinfo = _read_text(Path("/proc/cpuinfo"))
        if cpuinfo:
            for line in cpuinfo.splitlines():
                if line.startswith("model name") and hw["cpu_model"] == platform.machine():
                    hw["cpu_model"] = line.split(":", 1)[1].strip()
                elif not flags and (line.startswith("flags") or line.startswith("Features")):
                    flags = line.split(":", 1)[1].lower().split()
                elif line.startswith("cpu MHz") and hw["max_ghz"] == 3.0:
                    try:
                        hw["max_ghz"] = round(float(line.split(":", 1)[1].strip()) / 1000.0, 3)
                    except ValueError:
                        pass
        hw["simd_flags"] = [f for f in interesting_simd if f in flags]
        caches = _probe_linux_caches()
        for key, lkey in (("l1_d_kb", "l1d_kb"), ("l2_u_kb", "l2_kb"), ("l3_u_kb", "l3_kb")):
            if key in caches:
                hw["caches_kb"][key] = caches[key]
            elif lkey in ls:
                hw["caches_kb"][key] = ls[lkey]
        meminfo = _read_text(Path("/proc/meminfo"))
        if meminfo:
            m = re.search(r"MemTotal:\s+(\d+)\s+kB", meminfo)
            if m:
                hw["ram_gb"] = round(int(m.group(1)) / (1024.0 * 1024.0), 2)

    elif hw["os"] == "darwin":
        brand = _run_quick(["sysctl", "-n", "machdep.cpu.brand_string"])
        if brand:
            hw["cpu_model"] = brand
        phys = _run_quick(["sysctl", "-n", "hw.physicalcpu"])
        if phys and phys.isdigit():
            hw["physical_cores"] = int(phys)
        mem = _run_quick(["sysctl", "-n", "hw.memsize"])
        if mem and mem.isdigit():
            hw["ram_gb"] = round(int(mem) / (1024.0 ** 3), 2)
        for sysctl_key, ckey in (
            ("hw.l1dcachesize", "l1_d_kb"),
            ("hw.l2cachesize", "l2_u_kb"),
            ("hw.l3cachesize", "l3_u_kb"),
        ):
            val = _run_quick(["sysctl", "-n", sysctl_key])
            if val and val.isdigit():
                hw["caches_kb"][ckey] = round(int(val) / 1024.0, 1)
        feat = _run_quick(["sysctl", "-n", "machdep.cpu.features", "machdep.cpu.leaf7_features"])
        if feat:
            toks = set(feat.lower().split())
            hw["simd_flags"] = [f for f in interesting_simd if f in toks]
        elif "arm64" in hw["arch"]:
            hw["simd_flags"] = ["neon", "asimd"]

    if hw["physical_cores"] is None:
        hw["physical_cores"] = max(1, hw["logical_cores"])
    if threads_override and threads_override > 0:
        hw["active_cores"] = threads_override
    else:
        hw["active_cores"] = hw["physical_cores"]

    if shutil.which("nvidia-smi"):
        nv = _run_quick([
            "nvidia-smi",
            "--query-gpu=name,memory.total,compute_cap,clocks.max.sm",
            "--format=csv,noheader,nounits",
        ])
        if nv:
            for row in nv.splitlines():
                parts = [p.strip() for p in row.split(",")]
                if len(parts) >= 2:
                    hw["gpus"].append({
                        "name": parts[0],
                        "vram_mb": int(parts[1]) if parts[1].isdigit() else parts[1],
                        "compute_cap": parts[2] if len(parts) > 2 else None,
                        "max_sm_mhz": int(parts[3]) if len(parts) > 3 and parts[3].isdigit() else None,
                    })

    simd_set = set(hw["simd_flags"])
    if "avx512f" in simd_set:
        fp32_lanes, fma_factor = 16, 2
    elif "avx2" in simd_set:
        fp32_lanes, fma_factor = 8, 2 if "fma" in simd_set else 1
    elif "neon" in simd_set or "asimd" in simd_set:
        fp32_lanes, fma_factor = 4, 2
    else:
        fp32_lanes, fma_factor = 4, 1

    hw["peak_gflops_fp32_est"] = round(
        hw["active_cores"] * hw["max_ghz"] * fp32_lanes * fma_factor,
        2,
    )
    return hw


def _measure_memcpy_bw_gbs(buf_bytes: int = 32 * 1024 * 1024, rounds: int = 7) -> dict[str, Any]:
    src = bytearray(os.urandom(1024 * 1024) * (buf_bytes // (1024 * 1024)))
    dst = bytearray(buf_bytes)
    memcpy_fn = None
    method = "python_slice_copy"

    if os.name == "posix":
        try:
            libc_name = ctypes.util.find_library("c")
            libc = ctypes.CDLL(libc_name)
            fn = libc.memcpy
            fn.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_size_t]
            fn.restype = ctypes.c_void_p
            memcpy_fn = fn
            method = "libc_memcpy"
        except (OSError, AttributeError):
            memcpy_fn = None

    if memcpy_fn is not None:
        src_buf = (ctypes.c_char * buf_bytes).from_buffer(src)
        dst_buf = (ctypes.c_char * buf_bytes).from_buffer(dst)
        src_ptr = ctypes.addressof(src_buf)
        dst_ptr = ctypes.addressof(dst_buf)
        for _ in range(2):
            memcpy_fn(dst_ptr, src_ptr, buf_bytes)
        times_s: list[float] = []
        for _ in range(rounds):
            t0 = time.perf_counter_ns()
            memcpy_fn(dst_ptr, src_ptr, buf_bytes)
            t1 = time.perf_counter_ns()
            times_s.append((t1 - t0) / 1e9)
    else:
        for _ in range(2):
            dst[:] = src
        times_s = []
        for _ in range(rounds):
            t0 = time.perf_counter_ns()
            dst[:] = src
            t1 = time.perf_counter_ns()
            times_s.append((t1 - t0) / 1e9)

    med_s = statistics.median(times_s)
    # Count read + write traffic (2 * buf_bytes) for effective DRAM copy bandwidth.
    gbs = (2.0 * buf_bytes) / max(med_s, 1e-12) / 1e9
    return {
        "bw_gbs": round(gbs, 2),
        "source": "measured",
        "method": method,
        "buffer_mb": round(buf_bytes / (1024.0 * 1024.0), 1),
        "rounds": rounds,
    }


def cmd_roofline(args: argparse.Namespace) -> int:
    hw = _probe_hardware(args.threads)
    if args.measure_bw:
        bw_info = _measure_memcpy_bw_gbs()
    else:
        est_bw = 24.0 * max(1, min(4, max(1, hw["active_cores"] // 4)))
        if hw["os"] == "darwin" and "arm64" in hw["arch"]:
            est_bw = 100.0
        bw_info = {
            "bw_gbs": round(est_bw, 2),
            "source": "estimated",
            "method": "architecture_heuristic",
        }

    bw_gbs = float(bw_info["bw_gbs"])
    peak_gflops = float(hw["peak_gflops_fp32_est"])
    ridge_point = round(peak_gflops / max(bw_gbs, 1e-9), 3)

    analysis: dict[str, Any] | None = None
    total_bytes = args.bytes
    total_flops = args.flops
    if total_bytes is not None or total_flops is not None:
        b = float(total_bytes or 0.0)
        f = float(total_flops or 0.0)
        t_mem_ms = (b / (bw_gbs * 1e9)) * 1000.0 if b > 0.0 else 0.0
        t_cmp_ms = (f / (peak_gflops * 1e9)) * 1000.0 if f > 0.0 else 0.0
        floor_ms = max(t_mem_ms, t_cmp_ms)
        intensity = (f / b) if (b > 0.0 and f > 0.0) else None
        if b > 0.0 and f == 0.0:
            regime = "memory-bound"
        elif f > 0.0 and b == 0.0:
            regime = "compute-bound"
        elif intensity is not None:
            if intensity < ridge_point * 0.85:
                regime = "memory-bound"
            elif intensity > ridge_point * 1.15:
                regime = "compute-bound"
            else:
                regime = "balanced"
        else:
            regime = "unknown"

        analysis = {
            "bytes": b,
            "flops": f,
            "items": args.items,
            "t_mem_ms": round(t_mem_ms, 6),
            "t_compute_ms": round(t_cmp_ms, 6),
            "floor_ms": round(floor_ms, 6),
            "operational_intensity": round(intensity, 4) if intensity is not None else None,
            "ridge_point_flops_per_byte": ridge_point,
            "regime": regime,
        }
        if args.current_ms is not None and floor_ms > 0.0:
            headroom_x = args.current_ms / floor_ms
            eff_pct = (floor_ms / max(args.current_ms, 1e-12)) * 100.0
            analysis["current_ms"] = args.current_ms
            analysis["headroom_x"] = round(headroom_x, 2)
            analysis["efficiency_pct"] = round(min(100.0, eff_pct), 2)
        if args.items and args.items > 0 and floor_ms > 0.0:
            analysis["floor_items_per_sec"] = round(args.items / (floor_ms / 1000.0), 2)

    payload = {
        "hardware": hw,
        "bandwidth": bw_info,
        "ridge_point_flops_per_byte": ridge_point,
        "analysis": analysis,
    }
    if args.format == "json":
        print(json.dumps(payload, indent=2))
        return 0

    lines = [
        "## Hardware & Roofline Profile",
        "",
        "| Metric | Value |",
        "|---|---|",
        f"| Host | {hw['os']} / {hw['arch']} |",
        f"| CPU | {hw['cpu_model']} ({hw['physical_cores']}p / {hw['logical_cores']}l cores @ {hw['max_ghz']} GHz) |",
        f"| SIMD | {', '.join(hw['simd_flags']) if hw['simd_flags'] else 'scalar/unknown'} |",
        f"| Caches (KiB) | {', '.join(f'{k}={v}' for k, v in hw['caches_kb'].items()) or 'unknown'} |",
        f"| Memory | {hw['ram_gb']} GiB |",
        f"| Peak FP32 (est) | {peak_gflops} GFLOP/s ({hw['active_cores']} active cores) |",
        f"| Memory BW ({bw_info['source']}) | {bw_gbs} GB/s ({bw_info['method']}) |",
        f"| Ridge Point | {ridge_point} FLOPs/Byte |",
    ]
    if hw["gpus"]:
        for idx, g in enumerate(hw["gpus"]):
            lines.append(f"| GPU {idx} | {g['name']} (VRAM={g['vram_mb']} MB, SM={g.get('compute_cap')}) |")
    if analysis:
        lines.extend([
            "",
            "## Analytical Roofline Floor",
            "",
            "| Quantity | Value |",
            "|---|---|",
            f"| Bytes | {analysis['bytes']:.0f} |",
            f"| FLOPs | {analysis['flops']:.0f} |",
            f"| Operational Intensity | {analysis['operational_intensity']} FLOPs/Byte |",
            f"| Regime | `{analysis['regime']}` |",
            f"| t_mem / t_compute | {analysis['t_mem_ms']} ms / {analysis['t_compute_ms']} ms |",
            f"| Physics Floor | **{analysis['floor_ms']} ms** |",
        ])
        if "headroom_x" in analysis:
            lines.append(f"| Current vs Floor | {analysis['current_ms']} ms -> **{analysis['headroom_x']}x headroom** ({analysis['efficiency_pct']}% of floor) |")
        if "floor_items_per_sec" in analysis:
            lines.append(f"| Floor Throughput | {analysis['floor_items_per_sec']:,.1f} items/sec |")
    print("\n".join(lines))
    return 0


def _git_context(repo: Path) -> dict[str, Any]:
    sha = _run_quick(["git", "-C", str(repo), "rev-parse", "--short=12", "HEAD"])
    dirty_out = _run_quick(["git", "-C", str(repo), "status", "--porcelain"])
    return {
        "git_sha": sha or "none",
        "git_dirty": bool(dirty_out),
    }


def _wait4_proc(proc: subprocess.Popen[bytes], timeout_s: float) -> tuple[int, resource.struct_rusage | None]:
    if os.name != "posix":
        rc = proc.wait(timeout=timeout_s)
        return rc, None

    deadline = time.monotonic() + timeout_s
    delay = 0.0005
    while True:
        pid, status, rusage = os.wait4(proc.pid, os.WNOHANG)
        if pid != 0:
            rc = os.waitstatus_to_exitcode(status)
            proc.returncode = rc
            return rc, rusage
        remaining = deadline - time.monotonic()
        if remaining <= 0.0:
            proc.kill()
            _, status, rusage = os.wait4(proc.pid, 0)
            rc = os.waitstatus_to_exitcode(status)
            proc.returncode = rc
            raise subprocess.TimeoutExpired(proc.args, timeout_s)
        time.sleep(min(delay, remaining))
        delay = min(0.01, delay * 1.5)


def _run_one_trial(
    cmd: str,
    cwd: Path,
    timeout_s: float,
    metric_re: re.Pattern[str] | None,
) -> dict[str, Any]:
    # Anonymous temp files prevent deadlocks that hit PIPE before wait4 reaps the child.
    with tempfile.TemporaryFile(mode="w+b") as out_f, tempfile.TemporaryFile(mode="w+b") as err_f:
        t0 = time.perf_counter_ns()
        proc = subprocess.Popen(
            cmd,
            shell=True,
            cwd=str(cwd),
            stdout=out_f,
            stderr=err_f,
            close_fds=True,
        )
        rc, rusage = _wait4_proc(proc, timeout_s)
        t1 = time.perf_counter_ns()
        wall_ms = (t1 - t0) / 1e6

        out_f.seek(0)
        out_txt = out_f.read(MAX_CAPTURE_BYTES).decode("utf-8", errors="replace")
        err_f.seek(0)
        err_txt = err_f.read(MAX_CAPTURE_BYTES).decode("utf-8", errors="replace")

    if rc != 0:
        tail = (err_txt or out_txt).strip()[-400:]
        raise RuntimeError(f"command exited with {rc}: {tail}")

    if metric_re is not None:
        matches = list(metric_re.finditer(out_txt)) or list(metric_re.finditer(err_txt))
        if not matches:
            raise ValueError(f"metric regex /{metric_re.pattern}/ did not match command output")
        m = matches[-1]
        raw_val = m.group(1) if m.lastindex else m.group(0)
        value = float(raw_val)
    else:
        value = wall_ms

    if rusage is not None:
        # macOS reports ru_maxrss in bytes while Linux reports KiB.
        peak_rss_kb = (rusage.ru_maxrss / 1024.0) if sys.platform == "darwin" else float(rusage.ru_maxrss)
        cpu_ms = (rusage.ru_utime + rusage.ru_stime) * 1000.0
        majflt = int(rusage.ru_majflt)
        nivcsw = int(rusage.ru_nivcsw)
    else:
        peak_rss_kb = 0.0
        cpu_ms = wall_ms
        majflt = 0
        nivcsw = 0

    return {
        "value": value,
        "wall_ms": wall_ms,
        "cpu_ms": cpu_ms,
        "peak_rss_kb": peak_rss_kb,
        "majflt": majflt,
        "nivcsw": nivcsw,
    }


def _quantile(sorted_vals: list[float], q: float) -> float:
    n = len(sorted_vals)
    if n == 0:
        return 0.0
    if n == 1:
        return sorted_vals[0]
    pos = q * (n - 1)
    lo = int(math.floor(pos))
    hi = int(math.ceil(pos))
    if lo == hi:
        return sorted_vals[lo]
    frac = pos - lo
    return sorted_vals[lo] * (1.0 - frac) + sorted_vals[hi] * frac


def _summarize_trials(trials: list[dict[str, Any]]) -> dict[str, Any]:
    vals = [t["value"] for t in trials]
    svals = sorted(vals)
    med = statistics.median(vals)
    mean = statistics.mean(vals)
    q25 = _quantile(svals, 0.25)
    q75 = _quantile(svals, 0.75)
    mad = statistics.median([abs(v - med) for v in vals])
    std = statistics.stdev(vals) if len(vals) >= 2 else 0.0
    cv_pct = (std / abs(mean)) * 100.0 if abs(mean) > 1e-12 else 0.0
    return {
        "n": len(vals),
        "samples": [round(v, 6) for v in vals],
        "median": round(med, 6),
        "min": round(svals[0], 6),
        "p95": round(_quantile(svals, 0.95), 6),
        "mean": round(mean, 6),
        "iqr": round(q75 - q25, 6),
        "mad": round(mad, 6),
        "cv_pct": round(cv_pct, 2),
        "noisy_env": cv_pct > 10.0,
        "median_wall_ms": round(statistics.median([t["wall_ms"] for t in trials]), 6),
        "median_cpu_ms": round(statistics.median([t["cpu_ms"] for t in trials]), 6),
        "median_peak_rss_kb": round(statistics.median([t["peak_rss_kb"] for t in trials]), 1),
        "median_majflt": int(statistics.median([t["majflt"] for t in trials])),
    }


def _paired_stats(
    base_vals: list[float],
    cand_vals: list[float],
    higher_is_better: bool,
    boot_draws: int = 2000,
) -> tuple[float, list[float], float]:
    n = len(base_vals)
    ratios: list[float] = []
    diffs: list[float] = []
    for b, c in zip(base_vals, cand_vals):
        if higher_is_better:
            r = (c / b) if b > 0.0 else 1.0
            d = c - b
        else:
            r = (b / c) if c > 0.0 else 1.0
            d = b - c
        ratios.append(r)
        diffs.append(d)

    med_speedup = statistics.median(ratios)
    rng = random.Random(0x5EED)
    boot_meds: list[float] = []
    for _ in range(boot_draws):
        sample = [ratios[rng.randrange(n)] for _ in range(n)]
        boot_meds.append(statistics.median(sample))
    boot_meds.sort()
    ci95 = [round(_quantile(boot_meds, 0.025), 4), round(_quantile(boot_meds, 0.975), 4)]

    obs = abs(statistics.mean(diffs))
    if obs == 0.0:
        p_val = 1.0
    elif n <= 12:
        total = 1 << n
        hits = 0
        for mask in range(total):
            acc = 0.0
            for i in range(n):
                acc += diffs[i] if ((mask >> i) & 1) else -diffs[i]
            if abs(acc / n) >= obs - 1e-12:
                hits += 1
        p_val = hits / total
    else:
        hits = 0
        for _ in range(boot_draws):
            acc = 0.0
            for d in diffs:
                acc += d if rng.getrandbits(1) else -d
            if abs(acc / n) >= obs - 1e-12:
                hits += 1
        p_val = (hits + 1) / (boot_draws + 1)

    return round(med_speedup, 4), ci95, round(p_val, 6)


def _two_sample_stats(
    base_vals: list[float],
    cand_vals: list[float],
    higher_is_better: bool,
    draws: int = 2000,
) -> tuple[float, list[float], float]:
    b_med = statistics.median(base_vals)
    c_med = statistics.median(cand_vals)
    if higher_is_better:
        med_speedup = (c_med / b_med) if b_med > 0.0 else 1.0
        obs_diff = c_med - b_med
    else:
        med_speedup = (b_med / c_med) if c_med > 0.0 else 1.0
        obs_diff = b_med - c_med

    rng = random.Random(0x5EED)
    nb, nc = len(base_vals), len(cand_vals)
    boot_ratios: list[float] = []
    for _ in range(draws):
        sb = statistics.median([base_vals[rng.randrange(nb)] for _ in range(nb)])
        sc = statistics.median([cand_vals[rng.randrange(nc)] for _ in range(nc)])
        ratio = (sc / sb) if higher_is_better else (sb / sc)
        boot_ratios.append(ratio if (sb > 0.0 and sc > 0.0) else 1.0)
    boot_ratios.sort()
    ci95 = [round(_quantile(boot_ratios, 0.025), 4), round(_quantile(boot_ratios, 0.975), 4)]

    pooled = list(base_vals) + list(cand_vals)
    hits = 0
    for _ in range(draws):
        rng.shuffle(pooled)
        pb = statistics.median(pooled[:nb])
        pc = statistics.median(pooled[nb:])
        d = (pc - pb) if higher_is_better else (pb - pc)
        if abs(d) >= abs(obs_diff) - 1e-12:
            hits += 1
    p_val = (hits + 1) / (draws + 1)
    return round(med_speedup, 4), ci95, round(p_val, 6)


def _load_ledger(path: Path) -> list[dict[str, Any]]:
    if not path.is_file():
        return []
    rows: list[dict[str, Any]] = []
    for line in path.read_text(encoding="utf-8").splitlines():
        s = line.strip()
        if not s:
            continue
        rows.append(json.loads(s))
    return rows


def _append_ledger(path: Path, entry: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(entry, separators=(",", ":")) + "\n")


def _classify_verdict(
    speedup_x: float | None,
    ci95: list[float] | None,
    p_val: float | None,
    cand_med: float,
    higher_is_better: bool,
    min_effect_pct: float,
    floor_value: float | None,
) -> str:
    if speedup_x is None:
        return "BASELINE"
    if speedup_x < 1.0:
        return "REVERT_REGRESSION"
    gain_pct = (speedup_x - 1.0) * 100.0
    ci_crosses = bool(ci95 and ci95[0] <= 1.0 <= ci95[1])
    if gain_pct < min_effect_pct or (p_val is not None and p_val >= 0.05 and ci_crosses):
        return "REVERT_NOISE"
    if floor_value is not None:
        hit = (cand_med >= floor_value * 0.95) if higher_is_better else (cand_med <= floor_value * 1.05)
        if hit:
            return "FLOOR_HIT"
    return "KEEP"


def cmd_bench(args: argparse.Namespace) -> int:
    repo = Path(args.repo).resolve()
    git_meta = _git_context(repo)
    metric_re = re.compile(args.metric_regex) if args.metric_regex else None
    ledger_path = Path(args.ledger) if args.ledger else None
    ts_utc = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    if args.oracle_cmd:
        try:
            _run_one_trial(args.oracle_cmd, repo, args.timeout, None)
        except (RuntimeError, subprocess.TimeoutExpired) as exc:
            entry = {
                "timestamp": ts_utc,
                "label": args.label or "candidate",
                "verdict": "REJECT_ORACLE_FAIL",
                "cmd": args.cmd,
                "oracle_cmd": args.oracle_cmd,
                "oracle_error": str(exc),
                "hypothesis": args.hypothesis,
                "mechanism": args.mechanism,
                **git_meta,
            }
            if ledger_path:
                _append_ledger(ledger_path, entry)
            if args.format == "json":
                print(json.dumps(entry, indent=2))
            else:
                print(f"REJECT_ORACLE_FAIL: oracle gate `{args.oracle_cmd}` failed: {exc}")
            return 2

    baseline_summary: dict[str, Any] | None = None
    cand_trials: list[dict[str, Any]] = []
    base_trials: list[dict[str, Any]] = []

    if args.baseline_cmd:
        for _ in range(args.warmup):
            _run_one_trial(args.baseline_cmd, repo, args.timeout, metric_re)
            _run_one_trial(args.cmd, repo, args.timeout, metric_re)
        for i in range(args.runs):
            if i % 2 == 0:
                base_trials.append(_run_one_trial(args.baseline_cmd, repo, args.timeout, metric_re))
                cand_trials.append(_run_one_trial(args.cmd, repo, args.timeout, metric_re))
            else:
                cand_trials.append(_run_one_trial(args.cmd, repo, args.timeout, metric_re))
                base_trials.append(_run_one_trial(args.baseline_cmd, repo, args.timeout, metric_re))
        baseline_summary = _summarize_trials(base_trials)
        cand_summary = _summarize_trials(cand_trials)
        speedup_x, ci95, p_val = _paired_stats(
            [t["value"] for t in base_trials],
            [t["value"] for t in cand_trials],
            args.higher_is_better,
        )
        mode = "interleaved_ab"
        comp_source = "paired_baseline_cmd"
    else:
        for _ in range(args.warmup):
            _run_one_trial(args.cmd, repo, args.timeout, metric_re)
        for _ in range(args.runs):
            cand_trials.append(_run_one_trial(args.cmd, repo, args.timeout, metric_re))
        cand_summary = _summarize_trials(cand_trials)
        mode = "single_cmd"
        speedup_x = None
        ci95 = None
        p_val = None
        comp_source = None
        if ledger_path:
            existing = _load_ledger(ledger_path)
            base_rows = [r for r in existing if r.get("verdict") == "BASELINE" and r.get("candidate", {}).get("samples")]
            if base_rows:
                ref = base_rows[0]
                baseline_summary = ref["candidate"]
                speedup_x, ci95, p_val = _two_sample_stats(
                    baseline_summary["samples"],
                    cand_summary["samples"],
                    args.higher_is_better,
                )
                comp_source = f"ledger_baseline:{ref.get('label', 'baseline')}"

    verdict = _classify_verdict(
        speedup_x,
        ci95,
        p_val,
        cand_summary["median"],
        args.higher_is_better,
        args.min_effect_pct,
        args.floor_value,
    )

    entry = {
        "timestamp": ts_utc,
        "label": args.label or ("baseline" if verdict == "BASELINE" else "round"),
        "mode": mode,
        "verdict": verdict,
        "cmd": args.cmd,
        "baseline_cmd": args.baseline_cmd,
        "oracle_cmd": args.oracle_cmd,
        "higher_is_better": args.higher_is_better,
        "unit": "custom" if args.metric_regex else "ms",
        "floor_value": args.floor_value,
        "min_effect_pct": args.min_effect_pct,
        "comparison_source": comp_source,
        "speedup_x": speedup_x,
        "ci95": ci95,
        "p_value": p_val,
        "candidate": cand_summary,
        "baseline": baseline_summary,
        "hypothesis": args.hypothesis,
        "mechanism": args.mechanism,
        **git_meta,
    }
    if ledger_path:
        _append_ledger(ledger_path, entry)

    if args.format == "json":
        print(json.dumps(entry, indent=2))
        return 0

    unit = entry["unit"]
    lines = [
        f"## Benchmark Result: `{entry['label']}` ({verdict})",
        "",
        "| Metric | Value |",
        "|---|---|",
        f"| Mode | `{mode}` (`n={cand_summary['n']}`, warmup={args.warmup}) |",
        f"| Median (min / p95) | {cand_summary['median']} {unit} ({cand_summary['min']} / {cand_summary['p95']}) |",
        f"| Spread (IQR / MAD / CV) | {cand_summary['iqr']} / {cand_summary['mad']} / {cand_summary['cv_pct']}% |",
        f"| CPU / Peak RSS | {cand_summary['median_cpu_ms']} ms / {cand_summary['median_peak_rss_kb']} KiB |",
        f"| Git Context | `{git_meta['git_sha']}` (dirty={git_meta['git_dirty']}) |",
    ]
    if speedup_x is not None:
        lines.append(f"| Speedup vs Baseline | **{speedup_x}x** (95% CI {ci95}, p={p_val}) |")
    if args.floor_value is not None:
        rem = (
            (args.floor_value / max(cand_summary["median"], 1e-12))
            if args.higher_is_better
            else (cand_summary["median"] / max(args.floor_value, 1e-12))
        )
        lines.append(f"| Floor Target | {args.floor_value} {unit} ({rem:.2f}x remaining) |")
    if cand_summary["noisy_env"]:
        lines.append(f"| Environment Caveat | `noisy_env=true` (CV={cand_summary['cv_pct']}% > 10%; run interleaved A/B or more samples) |")
    print("\n".join(lines))
    return 0


def _classify_source_file(rel_path: str, allowed_exts: set[str]) -> tuple[bool, bool] | None:
    p = Path(rel_path)
    if p.name.lower() in LOCK_NAMES:
        return None
    if any(part in SKIP_DIRS for part in p.parts[:-1]):
        return None
    ext = p.suffix.lower()
    if ext not in allowed_exts:
        return None
    lower_parts = {part.lower() for part in p.parts[:-1]}
    name_l = p.name.lower()
    is_test_file = bool(lower_parts & TEST_DIR_NAMES) or (
        name_l.startswith("test_")
        or name_l.endswith(("_test.py", "_test.rs", "_test.go", ".test.ts", ".spec.ts", ".test.js", ".spec.js"))
    )
    return True, is_test_file


def _count_text_metrics(text: str, ext: str, is_test_file: bool) -> dict[str, int]:
    src_loc = 0
    test_loc = 0
    comment_loc = 0
    blank_loc = 0
    test_fns = 0

    in_block_comment = False
    in_py_doc = False
    py_doc_delim = ""
    in_rust_cfg_test = False
    rust_cfg_pending_brace = False
    rust_test_brace_depth = 0

    for raw in text.splitlines():
        line = raw.strip()
        if not line:
            blank_loc += 1
            continue

        is_comment = False
        if ext == ".py":
            if in_py_doc:
                is_comment = True
                if py_doc_delim in line:
                    in_py_doc = False
            elif line.startswith("#"):
                is_comment = True
            elif line.startswith(('"""', "'''")):
                delim = line[:3]
                is_comment = True
                if line.count(delim) == 1:
                    in_py_doc = True
                    py_doc_delim = delim
        else:
            if in_block_comment:
                is_comment = True
                if "*/" in line:
                    in_block_comment = False
            elif line.startswith("//"):
                is_comment = True
            elif line.startswith("/*"):
                is_comment = True
                if "*/" not in line[2:]:
                    in_block_comment = True

        if is_comment:
            comment_loc += 1
            continue

        if ext == ".rs" and not is_test_file:
            if not in_rust_cfg_test and "#[cfg(test)]" in line:
                rust_cfg_pending_brace = True
            if rust_cfg_pending_brace or in_rust_cfg_test:
                opens = line.count("{")
                closes = line.count("}")
                if rust_cfg_pending_brace:
                    if opens > 0:
                        in_rust_cfg_test = True
                        rust_cfg_pending_brace = False
                        rust_test_brace_depth = opens - closes
                    test_loc += 1
                    if any(pat.search(raw) for pat in TEST_FN_PATTERNS):
                        test_fns += 1
                    if in_rust_cfg_test and rust_test_brace_depth <= 0:
                        in_rust_cfg_test = False
                    continue
                rust_test_brace_depth += opens - closes
                test_loc += 1
                if any(pat.search(raw) for pat in TEST_FN_PATTERNS):
                    test_fns += 1
                if rust_test_brace_depth <= 0:
                    in_rust_cfg_test = False
                continue

        if is_test_file:
            test_loc += 1
        else:
            src_loc += 1

        if any(pat.search(raw) for pat in TEST_FN_PATTERNS):
            test_fns += 1

    return {
        "source_code_loc": src_loc,
        "test_code_loc": test_loc,
        "comment_loc": comment_loc,
        "blank_loc": blank_loc,
        "test_fn_count": test_fns,
        "files": 1,
    }


def _scan_worktree_loc(repo: Path, target_paths: list[str], exts: set[str]) -> dict[str, int]:
    totals = {
        "source_code_loc": 0,
        "test_code_loc": 0,
        "comment_loc": 0,
        "blank_loc": 0,
        "test_fn_count": 0,
        "files": 0,
    }
    seen_files: set[Path] = set()
    for raw_p in target_paths:
        p = Path(raw_p)
        full = p if p.is_absolute() else (repo / p)
        if full.is_file():
            candidates = [full]
        elif full.is_dir():
            candidates = []
            for root, dirs, files in os.walk(full):
                dirs[:] = [d for d in dirs if d not in SKIP_DIRS]
                for fn in files:
                    candidates.append(Path(root) / fn)
        else:
            continue

        for fp in candidates:
            rp = fp.resolve()
            if rp in seen_files:
                continue
            seen_files.add(rp)
            try:
                rel = str(rp.relative_to(repo))
            except ValueError:
                rel = rp.name
            cls = _classify_source_file(rel, exts)
            if cls is None:
                continue
            _, is_test = cls
            txt = _read_text(rp)
            if txt is None:
                continue
            m = _count_text_metrics(txt, rp.suffix.lower(), is_test)
            for k, v in m.items():
                totals[k] += v
    return totals


def _scan_git_ref_loc(repo: Path, base_ref: str, target_paths: list[str], exts: set[str]) -> dict[str, int]:
    prefixes: list[str] = []
    for raw_p in target_paths:
        p = Path(raw_p)
        if p.is_absolute():
            try:
                rel = str(p.resolve().relative_to(repo))
            except ValueError:
                rel = "."
        else:
            rel = str(p)
        norm = rel.strip("./")
        if norm and norm != ".":
            prefixes.append(norm.rstrip("/"))

    ls_res = subprocess.run(
        ["git", "-C", str(repo), "ls-tree", "-r", "-z", "--name-only", base_ref],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=False,
    )
    if ls_res.returncode != 0:
        raise RuntimeError(f"git ls-tree failed for ref {base_ref!r}: {ls_res.stderr.decode('utf-8', 'replace').strip()}")

    selected: list[tuple[str, bool]] = []
    for raw_entry in ls_res.stdout.split(b"\x00"):
        if not raw_entry:
            continue
        rel = raw_entry.decode("utf-8", errors="replace")
        if prefixes and not any(rel == pf or rel.startswith(pf + "/") for pf in prefixes):
            continue
        cls = _classify_source_file(rel, exts)
        if cls is not None:
            selected.append((rel, cls[1]))

    totals = {
        "source_code_loc": 0,
        "test_code_loc": 0,
        "comment_loc": 0,
        "blank_loc": 0,
        "test_fn_count": 0,
        "files": 0,
    }
    if not selected:
        return totals

    batch_input = "".join(f"{base_ref}:{rel}\n" for rel, _ in selected).encode("utf-8")
    cat_res = subprocess.run(
        ["git", "-C", str(repo), "cat-file", "--batch"],
        input=batch_input,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=False,
    )
    if cat_res.returncode != 0:
        raise RuntimeError(f"git cat-file --batch failed: {cat_res.stderr.decode('utf-8', 'replace').strip()}")

    data = cat_res.stdout
    pos = 0
    for rel, is_test in selected:
        nl = data.find(b"\n", pos)
        if nl == -1:
            break
        hdr = data[pos:nl].decode("utf-8", errors="replace")
        pos = nl + 1
        parts = hdr.split()
        if len(parts) < 3 or parts[1] != "blob":
            continue
        size = int(parts[2])
        blob = data[pos : pos + size]
        pos += size + 1  # Trailing LF after blob payload.
        txt = blob.decode("utf-8", errors="replace")
        m = _count_text_metrics(txt, Path(rel).suffix.lower(), is_test)
        for k, v in m.items():
            totals[k] += v
    return totals


def cmd_loc(args: argparse.Namespace) -> int:
    repo = Path(args.repo).resolve()
    if args.ext:
        exts = {e if e.startswith(".") else f".{e}" for e in args.ext.split(",") if e.strip()}
    else:
        exts = set(DEFAULT_EXTS)

    current = _scan_worktree_loc(repo, args.paths, exts)
    baseline: dict[str, int] | None = None
    warnings: list[str] = []

    if args.base:
        baseline = _scan_git_ref_loc(repo, args.base, args.paths, exts)
        src_b = baseline["source_code_loc"]
        src_a = current["source_code_loc"]
        delta_pct = round(((src_a - src_b) / src_b) * 100.0, 2) if src_b > 0 else 0.0
        comp_x = round(src_b / max(src_a, 1), 2) if src_b > 0 else 1.0
        if current["test_fn_count"] < baseline["test_fn_count"]:
            warnings.append(
                f"TEST_EROSION_WARNING: test_fn_count dropped ({baseline['test_fn_count']} -> {current['test_fn_count']})"
            )
        if baseline["test_code_loc"] > 0 and current["test_code_loc"] < baseline["test_code_loc"] * 0.90:
            warnings.append(
                f"TEST_EROSION_WARNING: test_code_loc dropped >10% ({baseline['test_code_loc']} -> {current['test_code_loc']})"
            )
    else:
        delta_pct = None
        comp_x = None

    payload = {
        "repo": str(repo),
        "paths": args.paths,
        "base": args.base,
        "current": current,
        "baseline": baseline,
        "source_delta_pct": delta_pct,
        "compression_x": comp_x,
        "warnings": warnings,
    }
    if args.format == "json":
        print(json.dumps(payload, indent=2))
    else:
        lines = [
            "## LOC & Test Surface Audit",
            "",
            "| Metric | Current |" + (" Baseline | Delta |" if baseline else ""),
            "|---|---|" + ("---|---|" if baseline else ""),
        ]
        if baseline:
            lines.append(f"| Source Code LOC | {current['source_code_loc']} | {baseline['source_code_loc']} | {delta_pct:+.2f}% ({comp_x}x compression) |")
            lines.append(f"| Test Code LOC | {current['test_code_loc']} | {baseline['test_code_loc']} | {current['test_code_loc'] - baseline['test_code_loc']:+d} |")
            lines.append(f"| Test Functions | {current['test_fn_count']} | {baseline['test_fn_count']} | {current['test_fn_count'] - baseline['test_fn_count']:+d} |")
            lines.append(f"| Comments / Blank | {current['comment_loc']} / {current['blank_loc']} | {baseline['comment_loc']} / {baseline['blank_loc']} | - |")
        else:
            lines.append(f"| Source Code LOC | {current['source_code_loc']} |")
            lines.append(f"| Test Code LOC | {current['test_code_loc']} |")
            lines.append(f"| Test Functions | {current['test_fn_count']} |")
            lines.append(f"| Comments / Blank | {current['comment_loc']} / {current['blank_loc']} |")
            lines.append(f"| Scanned Files | {current['files']} |")
        for w in warnings:
            lines.append("")
            lines.append(w)
        print("\n".join(lines))

    if warnings and args.strict_no_test_drop:
        return 2
    return 0


def cmd_report(args: argparse.Namespace) -> int:
    path = Path(args.ledger)
    rows = _load_ledger(path)
    if not rows:
        print(f"No ledger entries found at {path}", file=sys.stderr)
        return 1

    baselines = [r for r in rows if r.get("verdict") == "BASELINE"]
    kept = [r for r in rows if r.get("verdict") in ("KEEP", "FLOOR_HIT")]
    reverted = [r for r in rows if r.get("verdict") in ("REVERT_REGRESSION", "REVERT_NOISE", "REJECT_ORACLE_FAIL")]

    best = max(kept, key=lambda r: float(r.get("speedup_x") or 0.0)) if kept else (baselines[0] if baselines else rows[0])
    caveats: list[str] = []
    if any(r.get("git_dirty") for r in rows):
        caveats.append("Some runs executed with uncommitted working tree modifications (`git_dirty=true`).")
    if any(r.get("candidate", {}).get("noisy_env") for r in rows):
        caveats.append("At least one run exceeded 10% CV (`noisy_env=true`).")

    payload = {
        "ledger": str(path),
        "rounds_total": len(rows),
        "kept_count": len(kept),
        "reverted_count": len(reverted),
        "best_round": best.get("label"),
        "best_speedup_x": best.get("speedup_x"),
        "caveats": caveats,
        "rounds": rows,
    }
    if args.format == "json":
        print(json.dumps(payload, indent=2))
        return 0

    lines = [
        f"## Breakthrough Ledger Report (`{path.name}`)",
        "",
        "| Round | Verdict | Median | Speedup | 95% CI | p-val | Peak RSS (KiB) | Mechanism / Note |",
        "|---|---|---|---|---|---|---|---|",
    ]
    for r in rows:
        cand = r.get("candidate") or {}
        med = f"{cand.get('median', '-')} {r.get('unit', '')}".strip()
        sp = f"{r['speedup_x']}x" if r.get("speedup_x") is not None else "-"
        ci = str(r["ci95"]) if r.get("ci95") else "-"
        pv = str(r["p_value"]) if r.get("p_value") is not None else "-"
        rss = str(cand.get("median_peak_rss_kb", "-"))
        note = r.get("mechanism") or r.get("oracle_error") or r.get("hypothesis") or "-"
        lines.append(f"| {r.get('label', '-')} | `{r.get('verdict')}` | {med} | {sp} | {ci} | {pv} | {rss} | {note} |")

    if reverted:
        lines.extend(["", "### Reverted or Rejected Rounds", ""])
        for r in reverted:
            reason = r.get("oracle_error") or r.get("hypothesis") or r.get("mechanism") or "did not clear threshold"
            lines.append(f"- `{r.get('label', 'round')}` (`{r.get('verdict')}`): {reason}")

    if caveats:
        lines.extend(["", "### Measurement Caveats", ""])
        for c in caveats:
            lines.append(f"- {c}")

    print("\n".join(lines))
    return 0


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description="Physics-floor roofline and interleaved A/B benchmark harness.")
    sub = p.add_subparsers(dest="subcommand", required=True)

    r = sub.add_parser("roofline", help="Probe hardware ceilings and analytical roofline floor.")
    r.add_argument("--measure-bw", action="store_true", help="Run a 32 MiB sequential copy bandwidth benchmark.")
    r.add_argument("--bytes", type=float, help="Bytes touched per task/pass.")
    r.add_argument("--flops", type=float, help="Floating-point ops per task/pass.")
    r.add_argument("--items", type=float, help="Logical items processed per task/pass.")
    r.add_argument("--current-ms", type=float, help="Current baseline latency in ms.")
    r.add_argument("--threads", type=int, help="Active thread/core count for scaling.")
    r.add_argument("--format", choices=("md", "json"), default="md")

    b = sub.add_parser("bench", help="Run oracle-gated benchmark and append JSONL ledger.")
    b.add_argument("--cmd", required=True, help="Candidate shell command to benchmark.")
    b.add_argument("--baseline-cmd", help="Baseline shell command for interleaved A/B pairing.")
    b.add_argument("--oracle-cmd", help="Correctness oracle command that must exit 0 before timing.")
    b.add_argument("--warmup", type=int, default=2)
    b.add_argument("--runs", type=int, default=9)
    b.add_argument("--timeout", type=float, default=120.0)
    b.add_argument("--metric-regex", help="Extract custom numeric metric via regex (last match, group 1 or 0).")
    b.add_argument("--higher-is-better", action="store_true")
    b.add_argument("--min-effect-pct", type=float, default=3.0)
    b.add_argument("--floor-value", type=float, help="Physics-floor reference target in metric units.")
    b.add_argument("--ledger", help="Path to JSONL round ledger file.")
    b.add_argument("--label", help="Short label for this round.")
    b.add_argument("--hypothesis", help="Pre-registered hypothesis for this round.")
    b.add_argument("--mechanism", help="Exact structural change or mechanism tested.")
    b.add_argument("--repo", default=".")
    b.add_argument("--format", choices=("md", "json"), default="md")

    l = sub.add_parser("loc", help="Measure source vs test LOC and guard against test deletion.")
    l.add_argument("--paths", nargs="+", default=["."], help="Files or directories relative to --repo.")
    l.add_argument("--base", help="Git ref (commit, tag, branch) to diff LOC and test count against.")
    l.add_argument("--repo", default=".")
    l.add_argument("--ext", help="Comma-separated file extensions override.")
    l.add_argument("--strict-no-test-drop", action="store_true")
    l.add_argument("--format", choices=("md", "json"), default="md")

    rep = sub.add_parser("report", help="Summarize JSONL round ledger.")
    rep.add_argument("--ledger", required=True)
    rep.add_argument("--format", choices=("md", "json"), default="md")

    return p


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.subcommand == "roofline":
        return cmd_roofline(args)
    if args.subcommand == "bench":
        return cmd_bench(args)
    if args.subcommand == "loc":
        return cmd_loc(args)
    if args.subcommand == "report":
        return cmd_report(args)
    return 1


if __name__ == "__main__":
    sys.exit(main())
