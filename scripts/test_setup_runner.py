import hashlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest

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

    def test_archive_traversal_and_links_are_refused(self):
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
