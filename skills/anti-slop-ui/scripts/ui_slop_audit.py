#!/usr/bin/env python3
"""Backwards-compatible static UI slop audit shim delegating to ui_gate.py."""
from __future__ import annotations

import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import ui_gate


if __name__ == "__main__":
    argv = list(sys.argv[1:])
    if "--url" not in argv and "--screenshots-dir" not in argv and "--static-only" not in argv:
        argv = ["--static-only", *argv]
    raise SystemExit(ui_gate.main(argv))
