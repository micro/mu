"""Black-box release check in a disposable container, never an existing account.

Run with /candidate/mu and optionally /previous/mu (the published v2 binary).
Uses synthetic account/app data and a local model fixture; no personal mail or
external model credentials are needed. The catalogue is fetched over real HTTPS.
"""
import argparse
import http.cookiejar
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from html.parser import HTMLParser
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid


class Forms(HTMLParser):
    def __init__(self):
        super().__init__()
        self.forms = []
        self.current = None

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == 'form':
            self.current = {}
        elif tag == 'input' and self.current is not None and attrs.get('name'):
            self.current[attrs['name']] = attrs.get('value', '')

    def handle_endtag(self, tag):
        if tag == 'form' and self.current is not None:
            self.forms.append(self.current)
            self.current = None


def eventually(check, seconds=90):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            value = check()
            if value:
                return value
        except (OSError, urllib.error.URLError):
            pass
        time.sleep(.2)
    raise AssertionError('Timed out waiting for release check')


def main(candidate, previous=None):
    # Enforce isolation before any runtime (including package init) is launched.
    if not Path('/.dockerenv').exists():
        raise RuntimeError('Run this check in a disposable Docker container')
    root = Path.home() / '.mu'
    if root.exists():
        raise RuntimeError('Refusing to touch an existing Mu data directory')
    answer = 'Release fixture response: persistence verified.'

    class Model(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_POST(self):
            self.rfile.read(int(self.headers['Content-Length']))
            body = json.dumps({'choices': [{'message': {'role': 'assistant', 'content': answer}, 'finish_reason': 'stop'}], 'usage': {'prompt_tokens': 1, 'completion_tokens': 1, 'total_tokens': 2}}).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    model = ThreadingHTTPServer(('127.0.0.1', 0), Model)
    threading.Thread(target=model.serve_forever, daemon=True).start()
    env = dict(os.environ, OPENAI_BASE_URL=f'http://127.0.0.1:{model.server_port}/v1',
               OPENAI_API_KEY='release-fixture', OPENAI_MODEL='release-fixture',
               AI_PROVIDER='local', BLOG_DIGESTS='off')
    origin = 'http://127.0.0.1:18080'
    cookies = http.cookiejar.CookieJar()
    web = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cookies))
    process = None
    token = ''

    def request(path, body=None, form=False, html=False):
        headers = {'Origin': origin, 'Accept': 'text/html' if html else 'application/json'}
        if body is not None:
            headers['Content-Type'] = 'application/x-www-form-urlencoded' if form else 'application/json'
            headers['X-CSRF-Token'] = next((c.value for c in cookies if c.name == 'csrf_token'), '')
            body = urllib.parse.urlencode(body).encode() if form else json.dumps(body).encode()
        with web.open(urllib.request.Request(origin + path, data=body, headers=headers), timeout=65) as response:
            raw = response.read().decode()
            assert '/login' not in response.url, 'Unexpected sign-in redirect: ' + path
            return raw if html else json.loads(raw)

    def call(endpoint, body):
        headers = {'Authorization': 'Bearer ' + token, 'Micro-Protocol': 'mucp/1',
                   'Micro-Service': 'assistant', 'Micro-Endpoint': endpoint,
                   'Micro-Id': str(uuid.uuid4()), 'Content-Type': 'application/json'}
        with urllib.request.urlopen(urllib.request.Request(origin + '/', data=json.dumps(body).encode(), headers=headers), timeout=30) as response:
            return json.load(response)

    with tempfile.TemporaryDirectory() as work, open('/tmp/release-check.log', 'w+') as log:
        def start(binary):
            nonlocal process
            process = subprocess.Popen([binary, '--serve', '--address', '127.0.0.1:18080'], env=env, cwd=work, stdout=log, stderr=log)
            eventually(lambda: urllib.request.urlopen(origin + '/login', timeout=2).status == 200)

        def stop():
            if process and process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=5)

        try:
            start(previous or candidate)
            request('/setup', {'username': 'release_check', 'password': str(uuid.uuid4()), 'provider': 'later'}, form=True, html=True)
            request('/apps/new', html=True)
            request('/apps/new', {'name': 'Upgrade fixture', 'slug': 'upgrade-fixture', 'html': '<h1>Saved fixture</h1>', 'public': False})
            value = [{'id': 'saved-playlist', 'videos': ['test-video']}]
            request('/apps/upgrade-fixture/sdk/store', {'op': 'set', 'key': 'playlists', 'value': value})
            request('/account/tokens', html=True)
            token = request('/account/tokens', {'name': 'release-check', 'client': 'api', 'permissions': ['read', 'write', 'api:agent']})['token']
            eventually(lambda: call('Assistant.ListAgents', {}))
            operation = call('Assistant.Submit', {'messageId': str(uuid.uuid4()), 'request': {'prompt': 'Reply with the fixture acknowledgement.', 'mode': 'ACCESS_MODE_PERSONAL'}})
            def completed():
                result = call('Assistant.ReadOperation', {'id': operation['id']})
                return result if result['state'] not in ('OPERATION_STATE_QUEUED', 'OPERATION_STATE_RUNNING') else None
            result = eventually(completed)
            assert result['state'] == 'OPERATION_STATE_SUCCEEDED', result['state']
            assert result['result']['text'] == answer
            stop()
            shutil.copytree(root, Path(work) / 'backup')
            start(candidate)
            for path in ('/home', '/inbox', '/agent', '/apps', '/services', '/apps/upgrade-fixture'):
                request(path, html=True)
            assert request('/apps/upgrade-fixture/sdk/store', {'op': 'get', 'key': 'playlists'})['result'] == value
            assert call('Assistant.ReadOperation', {'id': operation['id']})['result']['text'] == answer
            request('/apps/-/updates', html=True)
            catalogue = request('/apps/-/catalog?wait=1', html=True)
            forms = Forms()
            forms.feed(catalogue)
            install = next((f for f in forms.forms if f.get('slug') == 'video-playlists'), None)
            assert install and install.get('sha256'), 'Live catalogue did not expose Video Playlists installation'
            install['action'] = 'install'
            request('/apps/-/catalog', install, form=True, html=True)
            request('/apps/video-playlists', html=True)
            print('PASS: setup, private app/data, assistant fixture, restart/upgrade, account session, durable result, navigation, live HTTPS catalogue and checksummed install')
        except Exception:
            log.flush()
            log.seek(0)
            print(log.read()[-3000:])
            raise
        finally:
            stop()
            model.shutdown()


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('candidate')
    parser.add_argument('--previous')
    args = parser.parse_args()
    main(str(Path(args.candidate).resolve()), str(Path(args.previous).resolve()) if args.previous else None)
