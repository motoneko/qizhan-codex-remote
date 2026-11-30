"""Native macOS coverage; never enroll a real device or launch the user's Codex."""
import json
import os
import pathlib
import platform
import plistlib
import signal
import subprocess
import tempfile
import time
import zipfile

assert platform.system() == 'Darwin'
repo = pathlib.Path.cwd()
arch = 'arm64' if platform.machine() == 'arm64' else 'amd64'

def run(*args, ok=True, **kwargs):
    result = subprocess.run(args, capture_output=True, text=True, **kwargs)
    assert (result.returncode == 0) == ok, (args, result.stdout, result.stderr)
    return result

with tempfile.TemporaryDirectory(prefix='qizhan Mac 测试 & ') as tmp:
    root = pathlib.Path(tmp)
    package = root / 'package'
    with zipfile.ZipFile(repo / f'bin/installers/darwin-{arch}.zip') as z:
        z.extractall(package)
    bundle = package / 'pairing.json'
    metadata = dict(version=1, relay='https://portal.test', code='a'*64,
                    name='CI only', platform=f'darwin-{arch}', expires=int(time.time())+300)
    bundle.write_text(json.dumps(metadata))
    bundle.chmod(0o600)
    for script in package.glob('*.sh'):
        run('bash', '-n', str(script))
    run('bash', '-n', str(package / 'install.command'))
    run('bash', str(package / 'install-macos.sh'), '--check-only')
    metadata['platform'] = 'windows-amd64'
    bundle.write_text(json.dumps(metadata))
    run('bash', str(package / 'install-macos.sh'), '--check-only', ok=False)
    metadata['platform'] = f'darwin-{arch}'
    metadata['expires'] = int(time.time())-60
    bundle.write_text(json.dumps(metadata))
    run('bash', str(package / 'install-macos.sh'), '--check-only', ok=False)
    metadata['expires'] = int(time.time())+300
    bundle.write_text(json.dumps(metadata))
    with (package / 'qizhan-agent').open('ab') as f:
        f.write(b'tampered')
    run('bash', str(package / 'install-macos.sh'), '--check-only', ok=False)

    home = root / 'home'
    private = home / '.qizhan-codex/mac-desktop'
    private.mkdir(parents=True)
    binary = home / '.local/bin/qizhan-desktop-bridge'
    binary.parent.mkdir(parents=True)
    binary.write_text('#!/bin/sh\nexit 0\n')
    binary.chmod(0o755)
    plist = root / 'com.motoneko.test.plist'
    config = private / 'agent.json'
    log = private / 'agent.log'
    label = 'com.motoneko.qizhan-codex-test'
    generator = str(package / 'macos-launchagent.sh')
    run('bash', generator, label, str(binary), str(config), str(log), str(plist))
    data = plistlib.loads(plist.read_bytes())
    assert data['ProgramArguments'] == [str(binary), 'run', '--config', str(config)]
    assert data['Label'] == label and data['RunAtLoad'] and data['KeepAlive']
    assert data['StandardOutPath'] == str(log) and data['StandardErrorPath'] == str(log)
    assert plist.stat().st_mode & 0o777 == 0o600
    before = plist.read_bytes()
    run('bash', generator, label, str(binary), str(config), str(log), str(plist), ok=False)
    assert plist.read_bytes() == before

    # An actual native process records only test launcher variables, then stays alive
    # so a second launch must refuse to interrupt or duplicate the first process.
    source = root / 'fake.go'
    source.write_text('''package main
import("encoding/json";"os";"path/filepath";"time")
func main(){ b,_:=json.Marshal(map[string]any{"pid":os.Getpid(),"bridge":os.Getenv("CODEX_CLI_PATH"),"config":os.Getenv("QIZHAN_DESKTOP_CONFIG")}); os.WriteFile(filepath.Join(filepath.Dir(os.Getenv("QIZHAN_DESKTOP_CONFIG")),"observed.json"),b,0600);time.Sleep(time.Minute) }
''')
    app = root / 'Codex Test.app/Contents/MacOS/Codex Test'
    app.parent.mkdir(parents=True)
    run('go', 'build', '-o', str(app), str(source))
    desktop = private / 'desktop.json'
    desktop.write_text(json.dumps({'appExecutable': str(app)}))
    desktop.chmod(0o600)
    env = dict(os.environ, QIZHAN_INSTALL_HOME=str(home))
    observed = private / 'observed.json'
    pid = None
    try:
        run('bash', str(package / 'start-macos.sh'), env=env)
        for _ in range(100):
            if observed.exists():
                break
            time.sleep(.1)
        data = json.loads(observed.read_text())
        pid = data['pid']
        assert data['bridge'] == str(binary) and data['config'] == str(desktop)
        run('bash', str(package / 'start-macos.sh'), env=env, ok=False)
        os.kill(pid, 0)
        assert json.loads(observed.read_text())['pid'] == pid
    finally:
        if pid:
            os.kill(pid, signal.SIGTERM)
print('PASS native Mac package verification, wrong-platform/expiry/tamper rejection, private LaunchAgent, launcher and running-app protection')
