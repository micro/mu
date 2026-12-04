#!/usr/bin/env python3
"""Exercise maintenance policy without host privileges or real package commands."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SOURCE = Path(__file__).with_name('mu-maintain').read_text()
BODY = SOURCE.split("<<'MAINTENANCE'\n", 1)[1].rsplit('\nMAINTENANCE', 1)[0]

class MaintenanceTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.trace = self.root / 'trace'
        self.release = self.root / 'os-release'
        self.release.write_text('ID=ubuntu\nVERSION_ID=24.04\nPRETTY_NAME="Ubuntu 24.04"\n')
        self.script = self.root / 'helper'
        self.script.write_text(BODY.replace('/etc/os-release', str(self.release)).replace('/run/mu-maintenance.lock', str(self.root / 'lock')))
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        for command in ('id', 'logger', 'flock', 'apt-get', 'nginx', 'systemctl', 'date'):
            file = self.bin / command
            file.write_text('''#!/bin/sh
name=${0##*/}
printf '%s\\n' "$name $*" >> "$TEST_TRACE"
case "$name" in
 id) echo 0 ;;
 date) echo "${TEST_DATE:-20261204}" ;;
 nginx) exit "${NGINX_EXIT:-0}" ;;
 flock) exit "${LOCK_EXIT:-0}" ;;
 apt-get) exit "${APT_EXIT:-0}" ;;
esac
''')
            file.chmod(0o755)
        self.env = {'PATH': str(self.bin)+':/usr/bin:/bin', 'TEST_TRACE': str(self.trace)}

    def run_action(self, *args, **env):
        result = subprocess.run(['/bin/sh', str(self.script), *args], env=self.env | env, capture_output=True, text=True)
        trace = self.trace.read_text() if self.trace.exists() else ''
        return result, trace

    def test_unknown_and_extra_arguments_cannot_execute(self):
        for args in ((), ('reboot',), ('nginx-check', 'extra'), ('status; touch /tmp/injected',)):
            result, trace = self.run_action(*args)
            self.assertEqual(result.returncode, 64)
            self.assertEqual(trace, '')

    def test_unsupported_os_never_reaches_packages(self):
        self.release.write_text('ID=ubuntu\nVERSION_ID=22.10\nPRETTY_NAME="Ubuntu 22.10"\n')
        for action in ('packages-check', 'packages-update'):
            result, trace = self.run_action(action)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('migrate', result.stderr)
            self.assertNotIn('apt-get', trace)

    def test_expired_support_fails_closed(self):
        result, trace = self.run_action('packages-check', TEST_DATE='20290501')
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn('apt-get', trace)

    def test_package_check_only_simulates_after_refresh(self):
        result, trace = self.run_action('packages-check')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('apt-get -o APT::Update::Error-Mode=any update', trace)
        self.assertIn('apt-get --simulate --with-new-pkgs upgrade', trace)
        self.assertNotIn('systemctl', trace)

    def test_failed_refresh_stops_check(self):
        result, trace = self.run_action('packages-check', APT_EXIT='100')
        self.assertEqual(result.returncode, 100)
        self.assertNotIn('--simulate', trace)

    def test_failed_nginx_check_never_restarts_or_reloads(self):
        for action in ('nginx-reload', 'nginx-restart'):
            result, trace = self.run_action(action, NGINX_EXIT='1')
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn('systemctl', trace)

    def test_lock_contention_does_not_mutate_services(self):
        result, trace = self.run_action('nginx-reload', LOCK_EXIT='1')
        self.assertEqual(result.returncode, 75)
        self.assertNotIn('nginx -t', trace)
        self.assertNotIn('systemctl', trace)

if __name__ == '__main__':
    unittest.main()
