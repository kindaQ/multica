#!/usr/bin/env python3
"""Exercise the deployment entry point without building images or restarting services."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent


class SelfhostBuildTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.source = self.root / 'source checkout'
        self.deploy = self.root / 'existing deployment'
        self.bin = self.root / 'bin'
        for folder in (self.source / 'scripts', self.deploy, self.bin):
            folder.mkdir(parents=True)
        for file in ('Makefile', '.env.example', 'docker-compose.selfhost.yml', 'docker-compose.selfhost.build.yml'):
            shutil.copy(ROOT / file, self.source / file)
        for file in ('selfhost-build.sh', 'selfhost-wait.sh'):
            shutil.copy(ROOT / 'scripts' / file, self.source / 'scripts' / file)
        for file in ('docker-compose.selfhost.yml', 'docker-compose.selfhost.build.yml'):
            shutil.copy(ROOT / file, self.deploy / file)
        (self.source / '.env').write_text('FRONTEND_PORT=3999\n')
        (self.deploy / '.env').write_text('FRONTEND_PORT=23000\nJWT_SECRET=fixture\n')
        self.log = self.root / 'calls'
        script = '''#!/usr/bin/env python3
import json, os, sys
args=sys.argv[1:]
with open(os.environ['CALL_LOG'],'a') as f:
    f.write(json.dumps({'tool':os.path.basename(sys.argv[0]),'args':args,'cwd':os.getcwd(),'port':os.getenv('FRONTEND_PORT')})+'\\n')
if os.path.basename(sys.argv[0]) == 'curl': sys.exit(int(os.getenv('FAIL_HEALTH','0')))
if args[:2] == ['compose','version']: print('2.30.0')
if '--images' in args: print('multica-backend:dev\\nmultica-web:dev')
if 'port' in args: print('127.0.0.1:'+('28080' if 'backend' in args else '23000'))
if args and args[0]=='build' and os.getenv('FAIL_BUILD') and any(a.endswith('Dockerfile.web') for a in args): sys.exit(12)
'''
        for name in ('docker', 'curl'):
            p = self.bin / name
            p.write_text(script)
            p.chmod(0o755)

    def run_build(self, *args, **extra):
        env = dict(os.environ, PATH=f'{self.bin}:{os.environ["PATH"]}', CALL_LOG=str(self.log), SELFHOST_HEALTH_ATTEMPTS='1', SELFHOST_HEALTH_INTERVAL='0')
        # Avoid inheriting deployment controls from the developer's shell.
        for key in tuple(env):
            if key.startswith('SELFHOST_') and key not in ('SELFHOST_HEALTH_ATTEMPTS', 'SELFHOST_HEALTH_INTERVAL'):
                del env[key]
        env.update(extra)
        return subprocess.run(['make', 'selfhost-build', f'SELFHOST_DEPLOY_DIR={self.deploy}', *args], cwd=self.source, env=env, text=True, capture_output=True)

    def calls(self):
        return [json.loads(line) for line in self.log.read_text().splitlines()]

    def test_separate_directory_mirrors_and_target_environment(self):
        before = (self.deploy / '.env').read_text()
        result = self.run_build('SELFHOST_MIRROR=cn', 'SELFHOST_BUILD_NETWORK=host', 'SELFHOST_NPM_REGISTRY=https://custom.example', 'COMMIT=abc123')
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        calls = self.calls()
        builds = [c for c in calls if c['args'][0] == 'build']
        self.assertEqual(len(builds), 2)
        for call in builds:
            self.assertEqual(call['args'][-1], str(self.source))
            self.assertIn('host', call['args'])
            self.assertIn('APK_MIRROR=https://mirrors.aliyun.com/alpine', call['args'])
            self.assertIn('org.opencontainers.image.revision=abc123', call['args'])
        self.assertIn('GO_PROXY=https://goproxy.cn,direct', builds[0]['args'])
        self.assertIn('NPM_REGISTRY=https://custom.example', builds[1]['args'])
        up = next(c for c in calls if 'up' in c['args'])
        self.assertEqual(up['cwd'], str(self.deploy))
        self.assertEqual(up['port'], '23000')
        self.assertIn('--no-deps', up['args'])
        self.assertIn('--no-build', up['args'])
        self.assertEqual((self.deploy / '.env').read_text(), before)
        self.assertTrue(any(c['tool'] == 'curl' and 'http://localhost:23000' in c['args'] for c in calls))

    def test_failed_second_build_never_retags_or_deploys(self):
        result = self.run_build(FAIL_BUILD='1')
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(any(c['args'][0] == 'tag' or 'up' in c['args'] for c in self.calls()))

    def test_health_failure_is_reported(self):
        result = self.run_build(FAIL_HEALTH='1')
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn('Deployed source commit:', result.stdout)

    def test_missing_existing_environment_does_not_create_one(self):
        (self.deploy / '.env').unlink()
        result = self.run_build()
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.deploy / '.env').exists())
        self.assertFalse(any(c['args'][0] == 'build' for c in self.calls()))

    def test_official_defaults_and_first_install(self):
        (self.source / '.env').unlink()
        self.deploy = self.source
        result = self.run_build()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        builds = [c for c in self.calls() if c['args'][0] == 'build']
        self.assertIn('APK_MIRROR=https://dl-cdn.alpinelinux.org/alpine', builds[0]['args'])
        self.assertIn('NPM_REGISTRY=https://registry.npmjs.org', builds[1]['args'])
        self.assertNotIn('--no-deps', next(c for c in self.calls() if 'up' in c['args'])['args'])
        env = (self.source / '.env').read_text()
        self.assertRegex(env, r'JWT_SECRET=[a-f0-9]{64}')
        self.assertRegex(env, r'POSTGRES_PASSWORD=[a-f0-9]{48}')


if __name__ == '__main__':
    unittest.main()
