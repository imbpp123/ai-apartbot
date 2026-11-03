import hashlib
import io
import json
import os
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch
from types import SimpleNamespace

import deploy
import setup_runner


class RunnerSetupTests(unittest.TestCase):
    def payload(self):
        return {'version':'2.338.2','url':'https://github.com/actions/runner/releases/download/v2.338.2/actions-runner-linux-x64-2.338.2.tar.gz','sha256':'1'*64,'token':'private-registration-token'}

    def test_rejects_untrusted_archive_and_multiline_token_without_exposing_it(self):
        setup_runner.configuration(self.payload())
        for changes in [{'url':'https://example.invalid/runner.tar.gz'},{'version':'../bad'},{'sha256':'bad'},{'token':'private\nsecret'},{'extra':'private'}]:
            payload=self.payload()
            payload.update(changes)
            with self.assertRaises(setup_runner.SetupError) as error:
                setup_runner.configuration(payload)
            self.assertNotIn('private',str(error.exception))

    def test_corrupt_archive_is_refused_before_extraction(self):
        with tempfile.TemporaryDirectory() as temporary:
            path=Path(temporary)/'runner.tar.gz'
            path.write_bytes(b'fixture')
            setup_runner.verify_download(path,hashlib.sha256(b'fixture').hexdigest())
            with self.assertRaises(setup_runner.SetupError):
                setup_runner.verify_download(path,'0'*64)

    def test_archive_traversal_and_external_links_are_refused(self):
        for name,kind in [('../outside',tarfile.REGTYPE),('/outside',tarfile.REGTYPE),('link',tarfile.SYMTYPE)]:
            with self.subTest(name=name),tempfile.TemporaryDirectory() as temporary:
                root=Path(temporary)
                archive=root/'fixture.tar'
                with tarfile.open(archive,'w') as output:
                    item=tarfile.TarInfo(name)
                    item.type=kind
                    item.linkname='/outside' if kind==tarfile.SYMTYPE else ''
                    output.addfile(item,io.BytesIO())
                with self.assertRaises(setup_runner.SetupError):
                    setup_runner.extract(archive,root/'install')
                self.assertFalse((root/'install').exists())

    def test_official_style_relative_links_to_internal_files_are_preserved(self):
        with tempfile.TemporaryDirectory() as temporary:
            root=Path(temporary)
            archive=root/'fixture.tar'
            with tarfile.open(archive,'w') as output:
                item=tarfile.TarInfo('externals/node24/lib/npm.js')
                item.size=7
                output.addfile(item,io.BytesIO(b'fixture'))
                link=tarfile.TarInfo('externals/node24/bin/npm')
                link.type=tarfile.SYMTYPE
                link.linkname='../lib/npm.js'
                output.addfile(link)
            setup_runner.extract(archive,root/'install')
            self.assertTrue((root/'install/externals/node24/bin/npm').is_symlink())
            self.assertEqual((root/'install/externals/node24/bin/npm').read_bytes(),b'fixture')

    def test_existing_runner_must_match_repository_and_name(self):
        with tempfile.TemporaryDirectory() as temporary:
            path=Path(temporary)/'.runner'
            for url,name,valid in [('https://github.com/imbpp123/ai-apartbot','oneapp-wohnzilla',True),('https://github.com/imbpp123/newszilla','oneapp-wohnzilla',False),('https://github.com/imbpp123/ai-apartbot','other',False)]:
                path.write_text(json.dumps({'gitHubUrl':url,'agentName':name}))
                if valid:
                    setup_runner.check_identity(path)
                else:
                    with self.assertRaises(setup_runner.SetupError):
                        setup_runner.check_identity(path)

    def test_official_runner_settings_accept_utf8_bom(self):
        with tempfile.TemporaryDirectory() as temporary:
            path=Path(temporary)/'.runner'
            path.write_text(json.dumps({'gitHubUrl':'https://github.com/imbpp123/ai-apartbot','agentName':'oneapp-wohnzilla'}),encoding='utf-8-sig')
            setup_runner.check_identity(path)

    def test_registration_failure_can_be_retried_before_service_exists(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            for directory in ['opt/wohnzilla','etc/wohnzilla','etc/sudoers.d','etc/systemd/system','source']:
                (root/directory).mkdir(parents=True,exist_ok=True)
            source = root/'source'
            (source/'deploy.py').write_text('# reviewed helper\n')
            (source/'compose.production.yaml').write_text('services: {}\n')
            archive = io.BytesIO()
            with tarfile.open(fileobj=archive,mode='w:gz') as output:
                for name in ['config.sh','bin/runsvc.sh']:
                    item=tarfile.TarInfo(name)
                    item.size=0
                    output.addfile(item,io.BytesIO())
            data = archive.getvalue()
            payload = self.payload()
            payload['sha256'] = hashlib.sha256(data).hexdigest()
            account = [None]
            registrations = [0]
            runner = root/'opt/wohnzilla-runner'
            service = root/'etc/systemd/system/wohnzilla-runner.service'
            def path(value):
                value = str(value)
                return root/value.lstrip('/') if value.startswith(('/opt/','/etc/')) else Path(value)
            def get_account(name):
                if account[0] is None:
                    raise KeyError(name)
                return account[0]
            def run(args,environment=None):
                if args[0]=='useradd':
                    account[0]=SimpleNamespace(pw_uid=os.getuid() or 1001,pw_gid=os.getgid() or 1001,pw_dir='/var/lib/wohnzilla-runner')
                elif args[:2]==['id','-nG']:
                    return 'wohnzilla-runner'
                elif args[:2]==['systemctl','stop'] and not service.exists():
                    raise setup_runner.SetupError('Unit does not exist')
                elif args[0]=='runuser':
                    registrations[0]+=1
                    if registrations[0]==1:
                        raise setup_runner.SetupError('Registration token expired')
                    (runner/'.runner').write_text(json.dumps({'gitHubUrl':'https://github.com/imbpp123/ai-apartbot','agentName':'oneapp-wohnzilla'}))
                return ''
            with patch.object(setup_runner,'Path',side_effect=path),patch.object(setup_runner,'DIRECTORY',runner),patch.object(setup_runner,'MARKER',root/'etc/wohnzilla/runner-setup.json'),patch.object(setup_runner,'Paths',side_effect=lambda:deploy.Paths(root,owner=os.getuid())),patch.object(setup_runner,'protected_file',side_effect=lambda file,owner,mode=None:deploy.protected_file(file,os.getuid(),mode)),patch.object(setup_runner.pwd,'getpwnam',side_effect=get_account),patch.object(setup_runner,'run',side_effect=run),patch.object(setup_runner.urllib.request,'urlopen',side_effect=lambda *a,**k:io.BytesIO(data)):
                with self.assertRaises(setup_runner.SetupError):
                    setup_runner.install(source,payload)
                self.assertFalse(service.exists())
                payload['token']='new-registration-token'
                setup_runner.install(source,payload)
            self.assertTrue(service.is_file())
            self.assertEqual((root/'opt/wohnzilla/deploy.py').read_text(),'# reviewed helper\n')
            self.assertEqual(registrations[0],2)
