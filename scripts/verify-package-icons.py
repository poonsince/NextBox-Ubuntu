#!/usr/bin/python3
"""Resolve the packaged desktop icon using GTK and the target hicolor theme."""
import argparse
import configparser
import hashlib
import json
from pathlib import Path
import shutil
import tempfile

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("GdkPixbuf", "2.0")
from gi.repository import GdkPixbuf, Gio, GLib, Gtk


def verify(package_root):
    desktop = package_root / "usr/share/applications/org.nextbox.NextBox.desktop"
    entry = GLib.KeyFile()
    entry.load_from_file(str(desktop), GLib.KeyFileFlags.NONE)
    # Parse the real desktop entry without requiring its absolute Exec path to
    # be installed on the build machine (GDesktopAppInfo checks executability).
    icon = Gio.Icon.new_for_string(entry.get_string("Desktop Entry", "Icon"))
    source_theme = package_root / "usr/share/icons/hicolor"
    index = Path("/usr/share/icons/hicolor/index.theme")
    theme_config = configparser.ConfigParser(interpolation=None)
    theme_config.read(index)
    results = []
    with tempfile.TemporaryDirectory(prefix="nextbox-icon-check-") as temporary:
        icons = Path(temporary) / "icons"
        isolated_theme = icons / "hicolor"
        shutil.copytree(source_theme, isolated_theme)
        # Use the target distribution's directory declarations. The package must
        # never provide its own index to make an unsupported directory pass.
        shutil.copyfile(index, isolated_theme / "index.theme")
        theme = Gtk.IconTheme.new()
        theme.set_search_path([str(icons)])
        theme.set_custom_theme("hicolor")
        for scale in (1, 2):
            for size in (16, 24, 32, 48, 64, 96, 128, 256, 512):
                info = theme.lookup_by_gicon_for_scale(icon, size, scale, 0)
                if info is None:
                    raise ValueError(f"GTK cannot resolve {icon.to_string()} at {size}px, scale {scale}")
                filename = Path(info.get_filename()).resolve()
                if not filename.is_relative_to(isolated_theme):
                    raise ValueError(f"GTK resolved an icon outside the package: {filename}")
                pixbuf = info.load_icon()
                if pixbuf.get_width() <= 0 or pixbuf.get_height() <= 0:
                    raise ValueError(f"GTK decoded an empty icon: {filename}")
                results.append({"size": size, "scale": scale, "file": str(filename.relative_to(isolated_theme))})
        declared = set(theme_config.get("Icon Theme", "Directories").split(","))
        for filename in sorted(source_theme.rglob("*.png")):
            directory = str(filename.parent.relative_to(source_theme))
            if directory not in declared:
                raise ValueError(f"Packaged icon directory is not declared by hicolor: {directory}")
            size = theme_config.getint(directory, "Size")
            pixbuf = GdkPixbuf.Pixbuf.new_from_file(str(filename))
            if (pixbuf.get_width(), pixbuf.get_height()) != (size, size):
                raise ValueError(f"Icon dimensions do not match {directory}: {filename.name}")
    return {"status": "passed", "desktop_icon": icon.to_string(),
            "hicolor_index_sha256": hashlib.sha256(index.read_bytes()).hexdigest(),
            "lookups": results}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("package_root", type=Path, help="Root of an extracted .deb")
    args = parser.parse_args()
    try:
        print(json.dumps(verify(args.package_root.resolve()), indent=2))
    except (ValueError, OSError, GLib.Error) as error:
        parser.exit(1, f"Package icon verification failed: {error}\n")
