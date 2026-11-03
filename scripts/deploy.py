#!/usr/bin/env python3
"""Deploy a verified Wohnzilla image. Registry credentials arrive on stdin."""

import argparse
from contextlib import contextmanager, redirect_stderr
import fcntl
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import time


class DeployError(Exception):
    pass


def version_number(value):
    if not isinstance(value,str) or not re.fullmatch(r'v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)',value):
        raise DeployError('Expected a stable vX.Y.Z version')
    return tuple(int(part) for part in value[1:].split('.'))


def release(version, commit, image):
    version_number(version)
    if not isinstance(commit,str) or not re.fullmatch(r'[0-9a-f]{40}',commit):
        raise DeployError('Expected a full source commit')
    if not isinstance(image,str) or not re.fullmatch(r'ghcr\.io/imbpp123/wohnzilla@sha256:[0-9a-f]{64}',image):
        raise DeployError('Expected an immutable Wohnzilla image digest')
    return {'version':version,'commit':commit,'image':image}


def protected_file(path, owner, mode=None):
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != owner or stat.S_IMODE(info.st_mode) & 0o022:
        raise DeployError('Unexpected file ownership, permissions or type')
    if mode is not None and stat.S_IMODE(info.st_mode) != mode:
        raise DeployError('Private file permissions differ')


class Paths:
    def __init__(self, root=Path('/'), owner=0, session_owner=65532, project='wohnzilla'):
        self.owner = owner
        self.session_owner = session_owner
        self.project = project
        self.run = root / 'run/wohnzilla'
        self.lock = self.run / 'deploy.lock'
        self.state = root / 'srv/wohnzilla/deployment.json'
        self.config = root / 'etc/wohnzilla/production.env'
        self.session = root / 'srv/wohnzilla/telegram'
        self.compose = root / 'opt/wohnzilla/compose.production.yaml'


@contextmanager
def host_lock(paths):
    paths.run.mkdir(parents=True,mode=0o700,exist_ok=True)
    info = paths.run.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != paths.owner or stat.S_IMODE(info.st_mode) != 0o700:
        raise DeployError('Unexpected deployment runtime directory')
    descriptor = os.open(paths.lock,os.O_WRONLY|os.O_CREAT|os.O_NOFOLLOW,0o600)
    with os.fdopen(descriptor,'w') as lock:
        try:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        except BlockingIOError:
            raise DeployError('Another deployment is active') from None
        yield


def read_state(paths):
    if not paths.state.exists() and not paths.state.is_symlink():
        return {'current':None,'previous':None,'highest_version':'v0.0.0','releases':{}}
    protected_file(paths.state,paths.owner,0o600)
    try:
        state = json.loads(paths.state.read_text())
        version_number(state['highest_version'])
        for value in state['releases'].values():
            release(value['version'],value['commit'],value['image'])
        for key in ['current','previous']:
            value = state[key]
            if value is not None:
                release(value['version'],value['commit'],value['image'])
                if not isinstance(value['schema'],list) or any(type(n) is not int or n < 1 for n in value['schema']):
                    raise ValueError('Invalid schema state')
        return state
    except (ValueError,KeyError,TypeError,AttributeError):
        raise DeployError('Invalid deployment state; review it before continuing') from None


def save_state(paths,state):
    paths.state.parent.mkdir(parents=True,exist_ok=True)
    descriptor, name = tempfile.mkstemp(prefix='.deployment-',dir=paths.state.parent)
    with os.fdopen(descriptor,'w') as output:
        json.dump(state,output,sort_keys=True)
        output.write('\n')
        output.flush()
        os.fsync(output.fileno())
    os.replace(name,paths.state)


class Deployment:
    def __init__(self,paths,runtime):
        self.paths = paths
        self.runtime = runtime

    def apply(self,target):
        with host_lock(self.paths):
            state = read_state(self.paths)
            known = state['releases'].get(target['version'])
            if known is not None and known != target:
                raise DeployError('This version is pinned to another image or commit')
            self.runtime.preflight()
            current = state['current']
            if current is not None and all(current[key] == target[key] for key in target):
                self.runtime.ready(target)
                return
            if version_number(target['version']) < version_number(state['highest_version']):
                raise DeployError('An older release cannot replace a newer deployment')
            state['releases'][target['version']] = target
            save_state(self.paths,state)
            self.runtime.pull(target)
            self.runtime.verify_image(target)
            self.runtime.schema()
            self.runtime.stop()
            self.runtime.migrate(target)
            try:
                self.runtime.start(target)
                self.runtime.ready(target)
                schema = self.runtime.schema()
            except (DeployError,OSError,subprocess.SubprocessError):
                self.runtime.stop()
                raise
            state['previous'] = current
            state['current'] = dict(target,schema=schema)
            state['highest_version'] = target['version']
            save_state(self.paths,state)

    def rollback(self):
        with host_lock(self.paths):
            state = read_state(self.paths)
            target = state['previous']
            if target is None:
                raise DeployError('No previous deployment is recorded')
            self.runtime.preflight()
            if self.runtime.schema() != target['schema']:
                raise DeployError('Rollback refused: database migration versions differ')
            self.runtime.pull(target)
            self.runtime.verify_image(target)
            self.runtime.stop()
            try:
                self.runtime.start(target)
                self.runtime.ready(target)
            except (DeployError,OSError,subprocess.SubprocessError):
                self.runtime.stop()
                raise
            state['previous'],state['current'] = state['current'],target
            save_state(self.paths,state)


def is_ready(logs,state,restarts,target):
    return state.get('Running') is True and not state.get('Restarting') and restarts == 0 and all(text in logs for text in [
        'version=' + target['version'], 'commit=' + target['commit'],
        'Telegram bot ready; starting long polling','Telegram account ready',
    ])


class Runtime:
    def __init__(self,paths,registry_directory,command=None):
        self.paths = paths
        self.environment = dict(os.environ,DOCKER_CONFIG=str(registry_directory),
            WOHNZILLA_ENV_FILE=str(paths.config),WOHNZILLA_SESSION_DIR=str(paths.session))
        self.command = command or subprocess.run

    def run(self,args,timeout=120,input=None,environment=None,combined=False):
        result = self.command(args,input=input,text=True,capture_output=True,timeout=timeout,env=environment or self.environment)
        if result.returncode:
            raise DeployError('Server command failed; private command output was suppressed')
        return (result.stdout + result.stderr if combined else result.stdout).strip()

    def compose(self,target,args):
        environment = dict(self.environment,WOHNZILLA_IMAGE=target['image'])
        return self.run(['docker','compose','-p',self.paths.project,'-f',str(self.paths.compose)]+args,timeout=360,environment=environment)

    def login(self,credentials):
        if not isinstance(credentials,dict) or set(credentials) != {'registry_user','registry_token'} or not all(isinstance(v,str) and v and '\n' not in v and '\0' not in v for v in credentials.values()):
            raise DeployError('Expected private registry credentials on stdin')
        self.run(['docker','login','ghcr.io','--username',credentials['registry_user'],'--password-stdin'],input=credentials['registry_token'])

    def preflight(self,require_session=True):
        protected_file(self.paths.config,self.paths.owner,0o600)
        protected_file(self.paths.compose,self.paths.owner)
        if require_session:
            protected_file(self.paths.session / 'account.json',self.paths.session_owner,0o600)
            if not (self.paths.session / 'account.json').stat().st_size:
                raise DeployError('Telegram session is empty')
        self.run(['docker','info','--format','{{.ServerVersion}}'])
        self.run(['docker','compose','version','--short'])
        self.compose({'image':'ghcr.io/imbpp123/wohnzilla:configuration-check'},['config','--quiet'])
        self.schema()

    def schema(self):
        command = ['runuser','-u','postgres','--','psql','-XAtw','-v','ON_ERROR_STOP=1','-d','wohnzilla','-c']
        exists = self.run(command + ["SELECT to_regclass('public.goose_db_version') IS NOT NULL;"])
        if exists == 'f':
            return []
        if exists != 't':
            raise DeployError('Cannot inspect database migration state')
        result = self.run(command + ["SELECT COALESCE(json_agg(version_id ORDER BY version_id),'[]'::json) FROM (SELECT DISTINCT ON (version_id) version_id,is_applied FROM public.goose_db_version ORDER BY version_id,id DESC) AS versions WHERE is_applied AND version_id > 0;"])
        values = json.loads(result)
        if not isinstance(values,list) or any(type(n) is not int or n < 1 for n in values):
            raise DeployError('Invalid database migration state')
        return values

    def pull(self,target):
        self.run(['docker','pull',target['image']],timeout=360)

    def verify_image(self,target):
        for binary,name in [('/usr/local/bin/apartbot','apartbot'),('/usr/local/bin/migrate','migrate')]:
            output = self.run(['docker','run','--rm','--read-only','--entrypoint',binary,target['image'],'--version'])
            if output != name + ' ' + target['version'] + ' (' + target['commit'] + ')':
                raise DeployError('Image build metadata does not match the release')

    def stop(self):
        self.compose({'image':'ghcr.io/imbpp123/wohnzilla:configuration-check'},['stop','application'])

    def migrate(self,target):
        self.compose(target,['run','--rm','--no-deps','--entrypoint','/usr/local/bin/migrate','application','up'])

    def start(self,target):
        self.compose(target,['up','-d','--no-deps','--force-recreate','application'])

    def ready(self,target,clock=time.monotonic,wait=time.sleep):
        identifier = self.compose(target,['ps','--all','--quiet','application'])
        if not re.fullmatch(r'[0-9a-f]{12,64}',identifier):
            raise DeployError('Expected exactly one application container')
        deadline = clock() + 120
        stable_since = None
        while clock() < deadline:
            info = json.loads(self.run(['docker','inspect',identifier]))[0]
            if info['Config']['Image'] != target['image']:
                raise DeployError('Application container uses another image')
            if info['RestartCount'] or not info['State']['Running']:
                raise DeployError('Application exited or restarted during startup')
            logs = self.run(['docker','logs',identifier],combined=True)
            if is_ready(logs,info['State'],info['RestartCount'],target):
                if stable_since is None:
                    stable_since = clock()
                if clock() - stable_since >= 10:
                    return
            wait(2)
        raise DeployError('Both Telegram clients did not become ready before timeout')


def main(args=None,source=None,output=None,errors=None):
    output,errors = output or sys.stdout,errors or sys.stderr
    source = source or sys.stdin
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action',choices=['check','deploy','rollback'])
    parser.add_argument('version',nargs='?')
    parser.add_argument('commit',nargs='?')
    parser.add_argument('image',nargs='?')
    try:
        with redirect_stderr(errors):
            options = parser.parse_args(args)
        target = release(options.version,options.commit,options.image) if options.action == 'deploy' else None
        if options.action != 'deploy' and any([options.version,options.commit,options.image]):
            raise DeployError('Unexpected deployment arguments')
        if os.geteuid() != 0:
            raise DeployError('Use the installed root deployment helper')
        paths = Paths()
        paths.run.mkdir(parents=True,mode=0o700,exist_ok=True)
        with tempfile.TemporaryDirectory(prefix='registry-',dir=paths.run) as directory:
            runtime = Runtime(paths,directory)
            runtime.login(json.load(source))
            if options.action == 'check':
                runtime.preflight(require_session=False)
            elif options.action == 'deploy':
                Deployment(paths,runtime).apply(target)
            else:
                Deployment(paths,runtime).rollback()
        print('Wohnzilla ' + options.action + ' completed.',file=output)
        return 0
    except SystemExit as error:
        return error.code
    except (DeployError,OSError,ValueError,subprocess.SubprocessError) as error:
        message = str(error) if isinstance(error,DeployError) else 'Deployment failed; private output was suppressed'
        print(message,file=errors)
        return 1


if __name__ == '__main__':
    sys.exit(main())
