#!/usr/bin/env python3
"""Backwards-compatible rendered Chromium UI gate shim delegating to ui_gate.py."""
from __future__ import annotations

import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import ui_gate


if __name__ == "__main__":
    raise SystemExit(ui_gate.main(sys.argv[1:]))
