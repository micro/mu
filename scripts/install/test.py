"""Installer regression checks; no network or real account directories."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

INSTALLER = Path(__file__).resolve().parents[2] / 'install.sh'


class InstallerTest(unittest.TestCase):
    def install(self, failure='', go=False):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            commands = root / 'commands'
            commands.mkdir()
            destination = root / 'bin'
            destination.mkdir()
            binary = destination / 'mu'
            binary.write_text('old binary')
            curl = commands / 'curl'
            curl.write_text('''#!/bin/sh
case "$*" in
  */releases/latest*)
    [ "$FAILURE" = metadata ] && exit 22
    echo '{"tag_name":"v3.0.0"}' ;;
  *)
    case "$*" in
      *releases/download/v3.0.0/mu-*) ;;
      *) exit 99 ;;
    esac
    while [ "$1" != "-o" ]; do shift; done
    shift
    [ "$FAILURE" = download ] && { echo partial > "$1"; exit 22; }
    [ "$FAILURE" = empty ] && { : > "$1"; exit 0; }
    echo 'release binary' > "$1" ;;
esac
''')
            curl.chmod(0o755)
            if go:
                tool = commands / 'go'
                tool.write_text('#!/bin/sh\nexit 99\n')
                tool.chmod(0o755)
            env = dict(os.environ, PATH=f'{commands}:{destination}:' + os.defpath,
                       MU_BIN_DIR=str(destination), MU_INSTALL_DIR=str(root / 'data'),
                       FAILURE=failure)
            result = subprocess.run(['sh', str(INSTALLER)], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode == 0, not failure, result.stdout + result.stderr)
            self.assertEqual(binary.read_text().strip(), 'old binary' if failure else 'release binary')
            self.assertEqual(list(destination.glob('.mu-download.*')), [])
            if not failure:
                self.assertTrue(os.access(binary, os.X_OK))

    def test_published_binary_even_with_go(self):
        self.install(go=True)

    def test_published_binary(self):
        self.install()

    def test_failure_preserves_existing_binary(self):
        for failure in ('metadata', 'download', 'empty'):
            with self.subTest(failure=failure):
                self.install(failure)


if __name__ == '__main__':
    unittest.main()
