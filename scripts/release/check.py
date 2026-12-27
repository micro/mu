"""Black-box release and recovery check in a disposable container.

Run with /candidate/mu and optionally /previous/mu (the published v2 binary).
The first boot has no model or provider credentials. It uses synthetic account,
app, mail, file, agent and workflow data, restores an actual checksummed backup
into a second HOME, and only then enables a local model fixture. No personal
data or external model credentials are used. The catalogue is fetched over real
HTTPS.
"""
import argparse
import http.cookiejar
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from html.parser import HTMLParser
from xml.sax.saxutils import escape as xml_escape
import json
import os
from pathlib import Path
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
    original_home = Path.home()
    root = original_home / '.mu'
    if root.exists():
        raise RuntimeError('Refusing to touch an existing Mu data directory')
    answer = 'Release fixture response: persistence verified.'
    username = 'release_check'
    password = str(uuid.uuid4())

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

    object_bytes = {}

    class ObjectStore(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def object_key(self):
            return urllib.parse.unquote(self.path.split('?', 1)[0]).removeprefix('/release-bucket/')

        def do_PUT(self):
            object_bytes[self.object_key()] = self.rfile.read(int(self.headers.get('Content-Length', '0')))
            self.send_response(200)
            self.end_headers()

        def do_GET(self):
            query = urllib.parse.parse_qs(urllib.parse.urlsplit(self.path).query)
            if query.get('list-type') == ['2']:
                prefix = query.get('prefix', [''])[0]
                keys = sorted(key for key in object_bytes if key.startswith(prefix))
                body = ('<ListBucketResult>' + ''.join(
                    f'<Contents><Key>{xml_escape(key)}</Key></Contents>' for key in keys
                ) + '<IsTruncated>false</IsTruncated></ListBucketResult>').encode()
                self.send_response(200)
                self.send_header('Content-Type', 'application/xml')
                self.send_header('Content-Length', str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            body = object_bytes.get(self.object_key())
            if body is None:
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_DELETE(self):
            object_bytes.pop(self.object_key(), None)
            self.send_response(204)
            self.end_headers()

    model = ThreadingHTTPServer(('127.0.0.1', 0), Model)
    threading.Thread(target=model.serve_forever, daemon=True).start()
    object_store = ThreadingHTTPServer(('127.0.0.1', 0), ObjectStore)
    threading.Thread(target=object_store.serve_forever, daemon=True).start()
    no_model_env = dict(os.environ, BLOG_DIGESTS='off')
    for key in ('AI_PROVIDER', 'ANTHROPIC_API_KEY', 'ATLASCLOUD_API_KEY',
                'ATLAS_API_KEY', 'GEMINI_API_KEY', 'OPENROUTER_API_KEY',
                'AIMLAPI_API_KEY', 'TRUSTEDROUTER_API_KEY', 'OPENAI_BASE_URL', 'OPENAI_API_KEY',
                'OPENAI_MODEL'):
        no_model_env.pop(key, None)
    model_env = dict(no_model_env,
                     OPENAI_BASE_URL=f'http://127.0.0.1:{model.server_port}/v1',
                     OPENAI_API_KEY='release-fixture',
                     OPENAI_MODEL='release-fixture', AI_PROVIDER='local')
    object_env = dict(no_model_env, S3_ENDPOINT=f'http://127.0.0.1:{object_store.server_port}',
                      S3_BUCKET='release-bucket', S3_REGION='release-fixture',
                      S3_ACCESS_KEY_ID='release-fixture', S3_SECRET_ACCESS_KEY='release-fixture')
    origin = 'http://127.0.0.1:18080'
    cookies = http.cookiejar.CookieJar()
    web = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cookies))
    process = None
    token = ''
    service_token = ''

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

    def check_no_model_home():
        home = request('/home', html=True)
        assert 'data-home-workspace' in home and 'data-ask-open' in home
        assert 'data-ask-panel' in home and 'data-ask-frame' in home
        assert 'id="command-form"' not in home
        panel = request('/agent?view=root', html=True)
        assert 'data-agent-unavailable' in panel
        assert 'No model is configured, so the agent cannot answer yet.' in panel
        assert 'Home, Inbox, apps and services still work without one.' in panel
        assert 'id="command-form"' not in panel
        assert 'href="/admin/config"' in panel

    def call(endpoint, body):
        headers = {'Authorization': 'Bearer ' + token, 'Micro-Protocol': 'mucp/1',
                   'Micro-Service': 'assistant', 'Micro-Endpoint': endpoint,
                   'Micro-Id': str(uuid.uuid4()), 'Content-Type': 'application/json'}
        with urllib.request.urlopen(urllib.request.Request(origin + '/', data=json.dumps(body).encode(), headers=headers), timeout=30) as response:
            return json.load(response)

    def service_call(service, endpoint, body):
        headers = {'Authorization': 'Bearer ' + service_token, 'Content-Type': 'application/json'}
        path = f'/api/v1/{service}/{endpoint}'
        try:
            with urllib.request.urlopen(urllib.request.Request(origin + path, data=json.dumps(body).encode(), headers=headers), timeout=30) as response:
                result = json.load(response)
                return result.get('data', result)
        except urllib.error.HTTPError as error:
            raise AssertionError(f'{path} returned HTTP {error.code}: {error.read().decode()}') from error

    with tempfile.TemporaryDirectory() as work, open('/tmp/release-check.log', 'w+') as log:
        def start(binary, runtime_env):
            nonlocal process
            process = subprocess.Popen([binary, '--serve', '--address', '127.0.0.1:18080'], env=runtime_env, cwd=work, stdout=log, stderr=log)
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
            # Prove that a fresh instance can be set up and used as a workspace
            # before an operator chooses or configures an AI provider.
            source_env = no_model_env if previous else object_env
            start(previous or candidate, source_env)
            request('/setup', {'username': username, 'password': password, 'provider': 'later'}, form=True, html=True)
            if previous is None:
                for path in ('/home', '/inbox', '/apps', '/services'):
                    request(path, html=True)
                check_no_model_home()
            request('/apps/new', html=True)
            request('/apps/new', {'name': 'Upgrade fixture', 'slug': 'upgrade-fixture', 'html': '<h1>Saved fixture</h1>', 'public': False})
            value = [{'id': 'saved-playlist', 'videos': ['test-video']}]
            request('/apps/upgrade-fixture/sdk/store', {'op': 'set', 'key': 'playlists', 'value': value})
            request('/account/tokens', html=True)
            token = request('/account/tokens', {
                'name': 'release-check', 'client': 'api',
                'permissions': ['read', 'write', 'api:agent'],
            })['token']
            if previous is None:
                service_token = request('/account/tokens', {
                    'name': 'release-check-services', 'client': 'services',
                    'services': ['mail', 'files'],
                })['token']

                # Exercise representative canonical records, not only the Apps
                # store. These are the records an operator is most likely to learn
                # were incomplete only after a real disaster: encrypted local mail,
                # file bytes, an owned agent and a private Studio workflow. The v2
                # upgrade source predates native workflows, so its existing app-data
                # fixture remains the forward-compatibility proof for that pass.
                mail_subject = 'Recovery fixture correspondence'
                mail_body = 'This private message must survive a staged restore.'
                sent = service_call('mail', 'send', {'to': username, 'subject': mail_subject, 'body': mail_body})
                assert sent['state'] == 'delivered' and sent['message_id']
                file_content = 'fixture,meaning\nrestore,verified\n'
                stored = service_call('files', 'put', {'name': 'recovery.csv', 'content': file_content})
                file_id = stored['file']['id']
                agent_name = 'Recovery fixture agent'
                created_agent = request('/agents/data', {
                    'action': 'save', 'name': agent_name,
                    'description': 'A private recovery fixture.',
                    'prompt': 'Return only the supplied fixture text.',
                    'scope_mode': 'all',
                }, form=True)
                assert created_agent['id'] and created_agent['name'] == agent_name
                workflow_name = 'Recovery fixture workflow'
                request('/studio?view=workflows', {
                    'action': 'save', 'name': workflow_name,
                    'description': 'A private workflow recovery fixture.',
                    'example': 'Synthetic input', 'agent1': 'micro-text',
                    'step1': 'Summarise the supplied fixture.',
                }, form=True, html=True)
                assert workflow_name in request('/studio?view=workflows', html=True)
            stop()

            # Exercise the operator-facing recovery commands rather than
            # treating a raw directory copy as evidence that restore works.
            if previous is None:
                assert any(key.startswith('files/') for key in object_bytes), 'file fixture did not use object storage'
                (root / '.env').write_text('RECOVERY_FIXTURE=portable-operator-config\n')
            archive = Path(work) / 'mu-backup.tar.gz'
            restored_home = Path(work) / 'restored-home'
            restored_home.mkdir()
            restored_root = restored_home / '.mu'
            subprocess.run([candidate, 'backup', 'create', str(archive)], env=source_env, cwd=work, check=True)
            subprocess.run([candidate, 'backup', 'verify', str(archive)], env=source_env, cwd=work, check=True)
            subprocess.run([candidate, 'backup', 'restore', str(archive), '--to', str(restored_root)], env=source_env, cwd=work, check=True)
            if previous is None:
                assert (restored_root / '.env').read_text() == 'RECOVERY_FIXTURE=portable-operator-config\n'

            # Deliberately omit the source object's environment. Restored
            # canonical bytes must work from the archive's local fallback.
            restored_no_model_env = dict(no_model_env, HOME=str(restored_home))
            start(candidate, restored_no_model_env)
            cookies.clear()
            request('/login', {'id': username, 'secret': password}, form=True, html=True)
            for path in ('/home', '/inbox', '/agent', '/apps', '/services', '/apps/upgrade-fixture'):
                request(path, html=True)
            check_no_model_home()
            assert request('/apps/upgrade-fixture/sdk/store', {'op': 'get', 'key': 'playlists'})['result'] == value
            if previous is None:
                restored_file = service_call('files', 'get', {'id': file_id})
                assert restored_file['content'] == file_content and not restored_file['binary']
                restored_mail = service_call('mail', 'search', {'query': 'Recovery fixture', 'limit': 10})
                restored_message = next(item for item in restored_mail['items'] if item['subject'] == mail_subject)
                restored_message = service_call('mail', 'read', {'id': restored_message['id']})['item']
                assert restored_message['body'] == mail_body
                restored_agents = request('/agents/data')
                assert any(item['id'] == created_agent['id'] and item['name'] == agent_name for item in restored_agents['agents'])
                restored_workflows = request('/studio?view=workflows', html=True)
                assert workflow_name in restored_workflows and 'A private workflow recovery fixture.' in restored_workflows
            stop()

            # Adding a provider later must make agent work available without
            # changing or re-running setup on the recovered instance.
            restored_model_env = dict(model_env, HOME=str(restored_home))
            start(candidate, restored_model_env)
            eventually(lambda: call('Assistant.ListAgents', {}))
            operation = call('Assistant.Submit', {'messageId': str(uuid.uuid4()), 'request': {'prompt': 'Reply with the fixture acknowledgement.', 'mode': 'ACCESS_MODE_PERSONAL'}})
            def completed():
                result = call('Assistant.ReadOperation', {'id': operation['id']})
                return result if result['state'] not in ('OPERATION_STATE_QUEUED', 'OPERATION_STATE_RUNNING') else None
            result = eventually(completed)
            assert result['state'] == 'OPERATION_STATE_SUCCEEDED', result['state']
            assert result['result']['text'] == answer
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
            print('PASS: no-model setup/navigation, app data, mail, object-backed files, agents, workflows and operator config, checksummed backup/verify/staged restore without the source object store, restored sign-in, provider added later, assistant result, live HTTPS catalogue and checksummed install')
        except Exception:
            log.flush()
            log.seek(0)
            print(log.read()[-3000:])
            raise
        finally:
            stop()
            model.shutdown()
            object_store.shutdown()


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('candidate')
    parser.add_argument('--previous')
    args = parser.parse_args()
    main(str(Path(args.candidate).resolve()), str(Path(args.previous).resolve()) if args.previous else None)
