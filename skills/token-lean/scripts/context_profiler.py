#!/usr/bin/env python3
"""Zero-overhead launcher for native Rust BPE file and JSONL session transcript profiler."""
from __future__ import annotations

import hashlib
import os
import subprocess
import sys


def main() -> None:
    here = os.path.dirname(os.path.abspath(__file__))
    src = os.path.join(here, "token_lean_core.rs")
    with open(src, "rb") as fh:
        digest = hashlib.sha256(fh.read()).hexdigest()[:16]
    bin_path = f"/tmp/token_lean_core_{digest}"
    if not os.access(bin_path, os.X_OK):
        tmp_path = f"{bin_path}.{os.getpid()}.tmp"
        res = subprocess.run(
            ["rustc", "-C", "opt-level=3", "--edition", "2021", src, "-o", tmp_path],
            check=False,
        )
        if res.returncode != 0:
            if os.path.exists(tmp_path):
                os.unlink(tmp_path)
            raise SystemExit(res.returncode)
        os.chmod(tmp_path, 0o755)
        os.replace(tmp_path, bin_path)
    os.execv(bin_path, [bin_path, "profile", *sys.argv[1:]])


if __name__ == "__main__":
    main()
