#!/usr/bin/env python3
"""Install the dedicated Wohnzilla runner; read registration input from stdin."""

import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import urllib.request

from deploy import DeployError, Paths, host_lock, protected_file


USER = 'wohnzilla-runner'
REPOSITORY = 'https://github.com/imbpp123/ai-apartbot'
NAME = 'oneapp-wohnzilla'
DIRECTORY = Path('/opt/wohnzilla-runner')
MARKER = Path('/etc/wohnzilla/runner-setup.json')
SERVICE = 'wohnzilla-runner.service'


class SetupError(Exception):
    pass


def configuration(payload):
    if not isinstance(payload,dict) or set(payload) != {'version','url','sha256','token'}:
        raise SetupError('Unexpected runner configuration')
    if not all(isinstance(v,str) and v and not any(c in v for c in '\r\n\0') for v in payload.values()):
        raise SetupError('Runner configuration must use nonempty single-line values')
    version = payload['version']
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+',version):
        raise SetupError('Invalid runner version')
    expected = 'https://github.com/actions/runner/releases/download/v'+version+'/actions-runner-linux-x64-'+version+'.tar.gz'
    if payload['url'] != expected or not re.fullmatch(r'[a-f0-9]{64}',payload['sha256']):
        raise SetupError('Expected an official versioned runner archive and SHA256')
    return payload


def verify_download(path,expected):
    checksum = hashlib.sha256()
    with path.open('rb') as source:
        for block in iter(lambda:source.read(1024*1024),b''):
            checksum.update(block)
    if checksum.hexdigest() != expected:
        raise SetupError('Runner archive checksum does not match')


def extract(path,directory):
    with tarfile.open(path) as archive:
        members = archive.getmembers()
        for member in members:
            parts = Path(member.name).parts
            if Path(member.name).is_absolute() or '..' in parts or not (member.isfile() or member.isdir() or member.issym()):
                raise SetupError('Runner archive contains unsafe entries')
            if member.issym():
                target = Path(os.path.normpath(str(Path(member.name).parent/member.linkname)))
                if Path(member.linkname).is_absolute() or '..' in target.parts:
                    raise SetupError('Runner archive link escapes its directory')
        directory.mkdir(mode=0o755)
        archive.extractall(directory,members=[member for member in members if not member.issym()])
        for member in members:
            if not member.issym():
                continue
            link = directory/member.name
            target = (link.parent/member.linkname).resolve()
            try:
                target.relative_to(directory.resolve())
                link.parent.resolve().relative_to(directory.resolve())
            except ValueError:
                raise SetupError('Runner archive link escapes its directory') from None
            if not target.is_file() or link.exists() or link.is_symlink():
                raise SetupError('Runner archive links must point to existing internal files')
            link.parent.mkdir(parents=True,exist_ok=True)
            link.symlink_to(member.linkname)


def check_identity(path):
    settings = json.loads(path.read_text(encoding='utf-8-sig'))
    if settings.get('gitHubUrl','').rstrip('/') != REPOSITORY or settings.get('agentName') != NAME:
        raise SetupError('Existing runner belongs to another repository or name')


def run(args,environment=None):
    result = subprocess.run(args,env=environment,capture_output=True,text=True,timeout=180)
    if result.returncode:
        raise SetupError('Runner setup command failed; private output was suppressed')
    return result.stdout.strip()


def install_file(path,text,mode):
    if path.exists() or path.is_symlink():
        protected_file(path,0)
    descriptor,name = tempfile.mkstemp(prefix='.wohnzilla-',dir=path.parent)
    with os.fdopen(descriptor,'w') as output:
        os.fchmod(output.fileno(),mode)
        output.write(text)
        output.flush()
        os.fsync(output.fileno())
    os.replace(name,path)


def install(source,payload):
    configuration(payload)
    for filename in ['deploy.py','compose.production.yaml']:
        protected_file(source/filename,0)
    managed = MARKER.exists()
    if managed:
        protected_file(MARKER,0,0o600)
        recorded = json.loads(MARKER.read_text())
        if recorded.get('repository') != REPOSITORY or recorded.get('name') != NAME:
            raise SetupError('Existing runner setup marker differs')
    try:
        account = pwd.getpwnam(USER)
    except KeyError:
        account = None
    if account is not None and (not managed or account.pw_uid == 0 or account.pw_dir != '/var/lib/wohnzilla-runner'):
        raise SetupError('Existing runner account is not managed here')
    if DIRECTORY.is_symlink() or (DIRECTORY.exists() and not managed):
        raise SetupError('Existing runner directory is not managed here')
    configured = (DIRECTORY/'.runner').exists()
    if configured:
        check_identity(DIRECTORY/'.runner')
    with tempfile.TemporaryDirectory(prefix='wohnzilla-runner-') as temporary:
        archive = Path(temporary)/'runner.tar.gz'
        if not DIRECTORY.exists():
            with urllib.request.urlopen(payload['url'],timeout=120) as response,archive.open('wb') as output:
                shutil.copyfileobj(response,output)
            verify_download(archive,payload['sha256'])
        with host_lock(Paths()):
            if managed and (Path('/etc/systemd/system')/SERVICE).exists():
                run(['systemctl','stop',SERVICE])
            if not managed:
                install_file(MARKER,json.dumps({'repository':REPOSITORY,'name':NAME,'version':payload['version']})+'\n',0o600)
            if account is None:
                run(['useradd','--system','--create-home','--home-dir','/var/lib/wohnzilla-runner','--shell','/usr/sbin/nologin',USER])
                account = pwd.getpwnam(USER)
            groups = run(['id','-nG',USER]).split()
            if any(group in groups for group in ['root','sudo','docker','adm']):
                raise SetupError('Runner account has unexpected privileged groups')
            if not DIRECTORY.exists():
                extract(archive,DIRECTORY)
                for base,directories,files in os.walk(DIRECTORY):
                    os.chown(base,account.pw_uid,account.pw_gid)
                    for name in files:
                        os.chown(Path(base)/name,account.pw_uid,account.pw_gid)
            install_file(Path('/opt/wohnzilla/deploy.py'),(source/'deploy.py').read_text(),0o700)
            install_file(Path('/opt/wohnzilla/compose.production.yaml'),(source/'compose.production.yaml').read_text(),0o644)
            policy = USER+' ALL=(root) NOPASSWD: /usr/bin/python3 -I /opt/wohnzilla/deploy.py *\n'
            candidate = Path(temporary)/'sudoers'
            candidate.write_text(policy)
            candidate.chmod(0o440)
            run(['visudo','-cf',str(candidate)])
            install_file(Path('/etc/sudoers.d/wohnzilla-runner'),policy,0o440)
            if not configured:
                environment = dict(os.environ,ACTIONS_RUNNER_INPUT_TOKEN=payload['token'])
                run(['runuser','-u',USER,'--',str(DIRECTORY/'config.sh'),'--unattended','--url',REPOSITORY,'--name',NAME,'--labels','wohnzilla-production','--work','_work'],environment)
                check_identity(DIRECTORY/'.runner')
            service = '''[Unit]
Description=Wohnzilla GitHub Actions runner
After=network-online.target docker.service
Wants=network-online.target

[Service]
User=wohnzilla-runner
Group=wohnzilla-runner
WorkingDirectory=/opt/wohnzilla-runner
ExecStart=/opt/wohnzilla-runner/bin/runsvc.sh
Restart=always
RestartSec=5
TimeoutStopSec=300
KillMode=process
UMask=0077

[Install]
WantedBy=multi-user.target
'''
            install_file(Path('/etc/systemd/system')/SERVICE,service,0o644)
            run(['systemd-analyze','verify',str(Path('/etc/systemd/system')/SERVICE)])
            run(['systemctl','daemon-reload'])
            run(['systemctl','enable','--now',SERVICE])
            run(['systemctl','is-active','--quiet',SERVICE])


def main(args):
    try:
        if os.geteuid() != 0 or len(args) != 1:
            raise SetupError('Run as root with the reviewed source directory')
        os.umask(0o077)
        install(Path(args[0]),json.load(sys.stdin))
    except (OSError,ValueError,KeyError,SetupError,DeployError,subprocess.SubprocessError,tarfile.TarError) as error:
        print(str(error) if isinstance(error,SetupError) else 'Runner setup failed; private output was suppressed',file=sys.stderr)
        return 1
    print('Wohnzilla runner installed. Production application not started.')
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
