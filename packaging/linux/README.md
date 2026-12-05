# Debian package inputs

`../../scripts/build-deb.sh` consumes already built Linux binaries and produces a
root-owned amd64 archive without root access. Maintainer scripts are only included
in the archive, never executed during the build. The service is started idle and
can only run a core after an authorized desktop client's request.

Only the maintained Markdown manuals in `docs/ubuntu/` are included. Test logs,
screenshots and other acceptance artifacts are kept outside the source tree or
under ignored `build/test-results/`; packaging does not require them.

The existing paw artwork is resized into the standard hicolor directories from
16x16 through 512x512. Do not install only a 1024x1024 icon: Ubuntu 22.04's
`index.theme` does not declare that directory. `verify-package-icons.py` uses real
GTK lookups in an isolated theme, including scale 2, so a host-installed icon
cannot conceal a broken package. Generation and verification require the system
Python, python3-gi and gir1.2-gtk-3.0. The hicolor-icon-theme runtime dependency
provides directory declarations and the dpkg trigger that refreshes the cache.

The systemd capability bound is the current implementation candidate, not a claim
that the smallest set or live TUN operation has been accepted. Do not add
`PrivateDevices=yes`: the service needs `/dev/net/tun`. `KillMode=control-group`
ensures normal package removal also stops its children.
