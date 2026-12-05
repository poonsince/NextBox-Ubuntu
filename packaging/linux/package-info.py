#!/usr/bin/env python3
"""Record actual packaged inputs and collect licenses from installed build inputs."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

root, pkg = map(Path, sys.argv[1:3])
app_version, package_version, depends = sys.argv[3:6]
doc = pkg / 'usr/share/doc/nextbox'
licenses = doc / 'licenses'
licenses.mkdir(parents=True)
cache = Path(subprocess.check_output(['go', 'env', 'GOMODCACHE'], text=True).strip())
builds = {}
modules = {}
for name in ('nextbox', 'nextbox-service', 'core/sing-box'):
    binary = pkg / 'usr/lib/nextbox' / name
    info = subprocess.check_output(['go', 'version', '-m', str(binary)], text=True)
    lines = info.splitlines()
    builds[name] = [lines[0].split(': ', 1)[1]] + lines[1:]
    pending = None
    for line in lines[1:]:
        parts = line.strip().split('\t')
        if parts[0] in ('dep', 'mod') and len(parts) >= 3:
            pending = parts[1]
            if parts[2] != '(devel)':
                modules[pending] = parts[2]
        elif parts[0] == '=>' and pending:
            modules.pop(pending, None)
            if parts[1].startswith('./'):
                modules[parts[1]] = 'local'
            else:
                modules[parts[1]] = parts[2]
# With -trimpath Go omits -ldflags from build metadata. Ask the service's
# side-effect-free version command; an incidental binary string is not proof.
service_binary = pkg / 'usr/lib/nextbox/nextbox-service'
service_info = json.loads(subprocess.check_output([str(service_binary), '--version'], text=True, timeout=5))
if service_info.get('version') != app_version or service_info.get('protocol') != 2:
    raise SystemExit('Service version mismatch: rebuild with -ldflags "-X main.Version=' + app_version + '"')
core = json.loads((pkg / 'usr/lib/nextbox/core/manifest.json').read_text())
cronet, cronet_version = core['cronet'].split()
modules[cronet] = cronet_version
modules['github.com/sagernet/sing-box'] = 'v' + core['version']

def escaped_module(name):
    return ''.join('!' + c.lower() if c.isupper() else c for c in name)

copied, missing = {}, []
for module, version in sorted(modules.items()):
    source = root / module if version == 'local' else cache / (escaped_module(module) + '@' + version)
    files = [p for p in source.glob('*') if p.is_file() and re.match(r'(LICENSE|LICENCE|COPYING|NOTICE)', p.name, re.I)]
    if not files:
        missing.append(module + '@' + version)
        continue
    dest = licenses / ('go-' + re.sub(r'[^A-Za-z0-9_.-]', '_', module))
    dest.mkdir()
    for path in files:
        shutil.copyfile(path, dest / path.name)
    copied[module + '@' + version] = [str((dest / p.name).relative_to(doc)) for p in files]
for name in ('github.com/sagernet/sing-box', cronet, 'github.com/wailsapp/wails/v2'):
    if not any(k.startswith(name + '@') for k in copied):
        raise SystemExit('Missing required component license in module cache: ' + name)
shutil.copyfile(root / 'LICENSE', licenses / 'NextBox-LICENSE')
# Include frontend dependency notices, including bundled font licenses.
lock = json.loads((root / 'frontend/package-lock.json').read_text())
for rel, meta in sorted(lock.get('packages', {}).items()):
    if not rel or meta.get('dev'):
        continue
    source = root / 'frontend' / rel
    files = [p for p in source.glob('*') if p.is_file() and re.match(r'(LICENSE|LICENCE|COPYING|NOTICE)', p.name, re.I)]
    if not files:
        missing.append('npm:' + rel)
        continue
    dest = licenses / ('npm-' + re.sub(r'[^A-Za-z0-9_.-]', '_', rel))
    dest.mkdir()
    for path in files:
        shutil.copyfile(path, dest / path.name)
    copied['npm:' + rel + '@' + meta.get('version', '?')] = [str((dest / p.name).relative_to(doc)) for p in files]
# The copied source tree has no git repository. State this explicitly and hash
# source inputs instead of claiming the upstream base is the current revision.
skip = {'node_modules', '.git', '.codegraph', 'dist', 'build', '.cache'}
hash_input = hashlib.sha256()
for path in sorted(root.rglob('*')):
    rel = path.relative_to(root)
    if any(part in skip for part in rel.parts) or not path.is_file():
        continue
    if path.suffix not in {'.go', '.mod', '.sum', '.json', '.vue', '.ts', '.css', '.sh', '.py'}:
        continue
    hash_input.update(str(rel).encode() + b'\0' + hashlib.sha256(path.read_bytes()).digest())
revision = os.environ.get('SOURCE_REVISION')
if not revision:
    git = subprocess.run(['git', '-C', str(root), 'rev-parse', 'HEAD'], capture_output=True, text=True)
    revision = git.stdout.strip() if git.returncode == 0 else None
binaries = {str(p.relative_to(pkg / 'usr/lib/nextbox')): hashlib.sha256(p.read_bytes()).hexdigest()
            for p in sorted((pkg / 'usr/lib/nextbox').rglob('*')) if p.is_file()}
installed = subprocess.check_output(['dpkg-query', '-W', '-f=${Package} ${Version}\n',
    'libgtk-3-0', 'libwebkit2gtk-4.1-0', 'libsecret-tools', 'dbus', 'policykit-1', 'systemd'], text=True).splitlines()
data = dict(application_version=app_version, package_version=package_version, architecture='amd64',
    target='Ubuntu 22.04 / GNOME / X11', source_revision=revision,
    upstream_base_revision='c6e1601d1f61fede1e24fef6c165612a6c93f24a',
    source_input_sha256=hash_input.hexdigest(), go_build_info=builds, core=core,
    declared_dependencies=depends, build_host_dependencies=installed, sha256=binaries,
    component_licenses=copied, license_files_not_found=missing,
    acceptance='Candidate only: package inspection does not prove installation, GUI, authorization, TUN or protocol acceptance.')
(doc / 'build-info.json').write_text(json.dumps(data, indent=2, sort_keys=True) + '\n')
if missing:
    print('License files not found for these embedded modules (review before redistribution): ' + ', '.join(missing), file=sys.stderr)
