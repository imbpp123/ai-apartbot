import fcntl
import io
import json
import os
from pathlib import Path
import tempfile
import subprocess
import unittest

import deploy


COMMIT = 'a' * 40
IMAGE = 'ghcr.io/imbpp123/wohnzilla@sha256:' + '1' * 64
NEW_IMAGE = 'ghcr.io/imbpp123/wohnzilla@sha256:' + '2' * 64


class Runtime:
    def __init__(self):
        self.events = []
        self.failure = None
        self.versions = [1]
        self.session = True

    def step(self, name):
        self.events.append(name)
        if self.failure == name:
            raise deploy.DeployError('Operation failed')

    def preflight(self, require_session=True):
        self.step('preflight')
        if require_session and not self.session:
            raise deploy.DeployError('Session missing')

    def pull(self, release):
        self.step('pull')

    def verify_image(self, release):
        self.step('verify_image')

    def schema(self):
        self.step('schema')
        return list(self.versions)

    def stop(self):
        self.step('stop')

    def migrate(self, release):
        self.step('migrate')

    def start(self, release):
        self.step('start')

    def ready(self, release):
        self.step('ready')


class DeployTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.paths = deploy.Paths(Path(self.temporary.name), owner=os.getuid(), session_owner=os.getuid())
        self.runtime = Runtime()
        self.engine = deploy.Deployment(self.paths, self.runtime)
        self.first = deploy.release('v1.0.0', COMMIT, IMAGE)
        self.second = deploy.release('v1.1.0', 'b' * 40, NEW_IMAGE)

    def state(self):
        return json.loads(self.paths.state.read_text())

    def test_rejects_unsafe_release_metadata(self):
        for version, commit, image in [('1.0.0',COMMIT,IMAGE),('v01.0.0',COMMIT,IMAGE),('v1.0.0-rc1',COMMIT,IMAGE),('v1.0.0','--help',IMAGE),('v1.0.0',COMMIT,'other@sha256:'+'1'*64),('v1.0.0',COMMIT,IMAGE+'\n')]:
            with self.subTest(version=version):
                with self.assertRaises(deploy.DeployError):
                    deploy.release(version,commit,image)

    def test_success_records_only_after_readiness_and_repeat_keeps_state(self):
        self.engine.apply(self.first)
        self.assertEqual(self.state()['current']['version'],'v1.0.0')
        self.assertEqual(self.state()['current']['schema'],[1])
        first = self.paths.state.read_bytes()
        self.runtime.events.clear()
        self.engine.apply(self.first)
        self.assertEqual(self.paths.state.read_bytes(),first)
        self.assertNotIn('stop',self.runtime.events)
        self.assertIn('ready',self.runtime.events)

    def test_missing_session_and_pull_failure_leave_old_instance_running(self):
        self.engine.apply(self.first)
        for failure in ['session','pull','verify_image','schema']:
            with self.subTest(failure=failure):
                self.runtime.events.clear()
                self.runtime.session = failure != 'session'
                self.runtime.failure = None if failure == 'session' else failure
                with self.assertRaises(deploy.DeployError):
                    self.engine.apply(self.second)
                self.assertNotIn('stop',self.runtime.events)
                self.assertEqual(self.state()['current']['version'],'v1.0.0')

    def test_migration_or_startup_failure_never_records_success(self):
        self.engine.apply(self.first)
        for failure in ['migrate','start','ready']:
            with self.subTest(failure=failure):
                self.runtime.failure = failure
                self.runtime.events.clear()
                with self.assertRaises(deploy.DeployError):
                    self.engine.apply(self.second)
                self.assertEqual(self.state()['current']['version'],'v1.0.0')
                self.assertIn('stop',self.runtime.events)
                if failure != 'migrate':
                    self.assertEqual(self.runtime.events[-1],'stop')

    def test_same_version_conflict_and_old_release_are_rejected(self):
        self.engine.apply(self.second)
        for candidate in [self.first,deploy.release('v1.1.0',COMMIT,IMAGE)]:
            self.runtime.events.clear()
            with self.assertRaises(deploy.DeployError):
                self.engine.apply(candidate)
            self.assertNotIn('stop',self.runtime.events)

    def test_rollback_refuses_schema_change_before_stopping(self):
        self.engine.apply(self.first)
        self.runtime.versions = [1,2]
        self.engine.apply(self.second)
        self.runtime.events.clear()
        with self.assertRaises(deploy.DeployError):
            self.engine.rollback()
        self.assertNotIn('stop',self.runtime.events)
        self.assertEqual(self.state()['current']['version'],'v1.1.0')

    def test_rollback_uses_previous_image_without_down_migrations(self):
        self.engine.apply(self.first)
        self.engine.apply(self.second)
        self.runtime.events.clear()
        self.engine.rollback()
        self.assertEqual(self.state()['current']['version'],'v1.0.0')
        self.assertEqual(self.state()['highest_version'],'v1.1.0')
        self.assertNotIn('migrate',self.runtime.events)

    def test_lock_and_corrupt_state_refuse_before_service_changes(self):
        self.paths.run.mkdir(parents=True)
        with open(self.paths.lock,'w') as lock:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
            with self.assertRaises(deploy.DeployError):
                self.engine.apply(self.first)
        self.assertEqual(self.runtime.events,[])
        self.paths.state.parent.mkdir(parents=True)
        self.paths.state.write_text('{bad')
        with self.assertRaises(deploy.DeployError):
            self.engine.apply(self.first)
        self.assertNotIn('stop',self.runtime.events)

    def test_ready_requires_both_clients_current_build_and_no_restart(self):
        logs = 'version=v1.0.0 commit=' + COMMIT + '\nTelegram bot ready; starting long polling\nTelegram account ready\n'
        self.assertTrue(deploy.is_ready(logs,{'Running':True,'Restarting':False},0,self.first))
        for changed in [logs.replace('Telegram account ready',''),logs.replace(COMMIT,'wrong')]:
            self.assertFalse(deploy.is_ready(changed,{'Running':True,'Restarting':False},0,self.first))
        self.assertFalse(deploy.is_ready(logs,{'Running':True,'Restarting':False},1,self.first))

    def test_cli_rejects_invalid_metadata_without_printing_registry_secret(self):
        errors = io.StringIO()
        result = deploy.main(['deploy','v1.0.0','--bad',IMAGE],io.StringIO('{"registry_token":"private"}'),io.StringIO(),errors)
        self.assertNotEqual(result,0)
        self.assertNotIn('private',errors.getvalue())

    def test_runtime_reads_stderr_logs_and_waits_for_stable_clients(self):
        clock = [0]
        def run(args,**kwargs):
            if 'compose' in args:
                return subprocess.CompletedProcess(args,0,'c'*64,'')
            if 'inspect' in args:
                info = {'Config':{'Image':IMAGE},'State':{'Running':True,'Restarting':False},'RestartCount':0}
                return subprocess.CompletedProcess(args,0,json.dumps([info]),'')
            return subprocess.CompletedProcess(args,0,'','version=v1.0.0 commit='+COMMIT+'\nTelegram bot ready; starting long polling\nTelegram account ready\n')
        def wait(seconds):
            clock[0] += seconds
        runtime = deploy.Runtime(self.paths,self.paths.run,command=run)
        runtime.ready(self.first,clock=lambda:clock[0],wait=wait)
        self.assertGreaterEqual(clock[0],10)

    def test_failed_registry_login_hides_token_and_command_output(self):
        def run(args,**kwargs):
            self.assertNotIn('private-token',args)
            return subprocess.CompletedProcess(args,1,'','private-token')
        runtime = deploy.Runtime(self.paths,self.paths.run,command=run)
        with self.assertRaises(deploy.DeployError) as result:
            runtime.login({'registry_user':'test-user','registry_token':'private-token'})
        self.assertNotIn('private-token',str(result.exception))

    def test_registry_input_rejects_wrong_json_types_before_commands(self):
        runtime = deploy.Runtime(self.paths,self.paths.run)
        for credentials in [None,[],['registry_user','registry_token'],{'registry_user':123,'registry_token':'private'}]:
            with self.subTest(type=type(credentials).__name__):
                with self.assertRaises(deploy.DeployError):
                    runtime.login(credentials)


if __name__ == '__main__':
    unittest.main()
