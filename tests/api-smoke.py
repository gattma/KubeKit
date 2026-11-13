#!/usr/bin/env python3
"""Read/test an already installed KubeKit; no cluster configuration changes."""
import argparse
import getpass
import http.cookiejar
import urllib.parse
import json
import time
import urllib.error
import urllib.request

parser = argparse.ArgumentParser()
parser.add_argument('--base', default='http://127.0.0.1:8080')
parser.add_argument('--username', default='admin')
parser.add_argument('--source', required=True)
parser.add_argument('--target', required=True, help='HTTP URL of the smoke-test nginx service')
parser.add_argument('--external', action='store_true')
args = parser.parse_args()
base = urllib.parse.urlsplit(args.base)
origin = base.scheme + '://' + base.netloc
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def api(path, data=None):
    req = urllib.request.Request(args.base + '/api/' + path,
        data=json.dumps(data).encode() if data is not None else None,
        headers={'Content-Type': 'application/json', 'Origin': origin})
    with opener.open(req, timeout=15) as response:
        return None if response.status == 204 else json.load(response)


def run(url, method='GET', status=None, exitcode=0, insecure=False):
    test = api('tests', {'namespace': args.source, 'url': url, 'method': method,
                        'connectTimeout': 5, 'timeout': 20, 'insecure': insecure})
    deadline = time.monotonic() + 85
    while time.monotonic() < deadline:
        test = api('tests/' + test['id'])
        if test.get('finished'):
            break
        time.sleep(1)
    else:
        raise AssertionError('Test did not finish: ' + str(test))
    metrics = test.get('metrics', {})
    assert metrics.get('exitcode') == exitcode, test
    assert test['state'] == ('completed' if exitcode == 0 else 'failed'), test
    if status is not None:
        assert metrics.get('http_code') == status, test
    print(method, url, '→', test['state'], metrics.get('http_code'), 'curl', exitcode)
    return test


password = getpass.getpass('KubeKit password: ')
try:
    api('auth/login', {'username': args.username, 'password': password})
finally:
    password = None
try:
    ns = api('namespaces')['namespaces']
    assert args.source in ns, ns
    assert api('namespaces/' + args.source + '/services') is not None
    run(args.target, status=200)
    run(args.target.rstrip('/') + '/missing', status=404)
    run(args.target, method='HEAD', status=200)
    run('http://does-not-exist.invalid/', exitcode=6)
    try:
        api('tests', {'namespace': 'not-allowed-' + str(int(time.time())), 'url': args.target})
    except urllib.error.HTTPError as error:
        assert error.code == 400, error
    else:
        raise AssertionError('Non-allowlisted namespace was accepted')
    if args.external:
        run('https://example.org/', status=200)
        run('https://expired.badssl.com/', exitcode=60)
        run('https://expired.badssl.com/', status=200, insecure=True)
    print('API smoke tests passed')

finally:
    api('auth/logout', {})
