import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).with_name('check_release.py').resolve()


class ReleaseProvenanceTests(unittest.TestCase):
    def test_only_stable_tag_at_a_main_commit_is_accepted(self):
        with tempfile.TemporaryDirectory() as directory:
            def git(*args):
                return subprocess.check_output(['git',*args],cwd=directory,text=True,stderr=subprocess.DEVNULL).strip()
            git('init','-b','main')
            git('config','user.email','fixture@example.invalid')
            git('config','user.name','Fixture')
            git('commit','--allow-empty','-m','Base')
            main = git('rev-parse','HEAD')
            git('update-ref','refs/remotes/origin/main',main)
            git('tag','v1.0.0')
            git('switch','-c','feature')
            git('commit','--allow-empty','-m','Unmerged')
            branch = git('rev-parse','HEAD')
            git('tag','v1.1.0')
            cases = [('v1.0.0',main,0),('v1.0.0',branch,1),('v1.1.0',branch,1),('v1.0.0-rc1',main,1),('v1.0.0','--help',1)]
            for version,commit,expected in cases:
                with self.subTest(version=version,commit=commit):
                    result = subprocess.run(['python3',str(SCRIPT),version,commit],cwd=directory,capture_output=True,text=True)
                    self.assertEqual(result.returncode,expected,result.stderr)
