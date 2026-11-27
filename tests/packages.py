"""Validate the client artifacts actually shipped in the production container."""
import hashlib
import pathlib
import sys
import zipfile

root = pathlib.Path(sys.argv[1])
for target in ('windows-amd64', 'linux-amd64', 'linux-arm64'):
    with zipfile.ZipFile(root / (target + '.zip')) as archive:
        names = set(archive.namelist())
        assert 'pairing.json' not in names, 'release templates must not contain enrollment credentials'
        assert {'LICENSE', 'THIRD_PARTY_NOTICES', 'THIRD_PARTY_GO_LICENSES.txt', 'SHA256SUMS'} <= names
        listed = set()
        for row in archive.read('SHA256SUMS').decode().splitlines():
            expected, name = row.split('  ', 1)
            assert '/' not in name and '\\' not in name and '..' not in name
            assert hashlib.sha256(archive.read(name)).hexdigest() == expected, name
            listed.add(name)
        assert listed == names - {'SHA256SUMS'}, 'all shipped files must be checked'
        if target.startswith('windows'):
            assert {'install.cmd', 'install.ps1', 'start-desktop.ps1', 'configure-desktop.ps1', 'install-windows.ps1'} <= names
            for executable in ('qizhan-agent.exe', 'qizhan-desktop-bridge.exe'):
                assert archive.read(executable).startswith(b'MZ')
        else:
            executable = archive.read('qizhan-agent')
            assert {'install.sh', 'install-linux.sh', 'install-wsl.ps1'} <= names
            assert executable.startswith(b'\x7fELF')
            assert int.from_bytes(executable[18:20], 'little') == (62 if target.endswith('amd64') else 183)
    print('PASS production client archive:', target)
