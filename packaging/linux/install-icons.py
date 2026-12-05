#!/usr/bin/python3
"""Scale the existing artwork into standard hicolor application directories."""
import argparse
import os
from pathlib import Path

import gi

gi.require_version("GdkPixbuf", "2.0")
from gi.repository import GdkPixbuf


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("source", type=Path)
parser.add_argument("theme_directory", type=Path)
args = parser.parse_args()
# Keep package directories readable and non-writable by the group regardless
# of the developer's umask; this process only writes the staging tree.
os.umask(0o022)
source = GdkPixbuf.Pixbuf.new_from_file(str(args.source))
for size in (16, 24, 32, 48, 64, 128, 256, 512):
    target = args.theme_directory / f"{size}x{size}/apps/nextbox.png"
    target.parent.mkdir(parents=True, exist_ok=True)
    icon = source.scale_simple(size, size, GdkPixbuf.InterpType.HYPER)
    icon.savev(str(target), "png", [], [])
    target.chmod(0o644)
