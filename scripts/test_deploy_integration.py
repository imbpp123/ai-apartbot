import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
import uuid

import deploy


@unittest.skipUnless(os.getenv('SETUP_POSTGRES_CONTAINER'),'set SETUP_POSTGRES_CONTAINER for Docker deployment checks')
class DeploymentIntegrationTests(unittest.TestCase):
    def test_real_compose_and_goose_migrations_with_fixture_telegram_clients(self):
        suffix = uuid.uuid4().hex[:10]
        database = 'wohnzilla-deploy-db-' + suffix
        image = 'wohnzilla-deploy-fixture:' + suffix
        project = 'wohnzilla-fixture-' + suffix
        commit = 'a'*40
        reference = 'ghcr.io/imbpp123/wohnzilla@sha256:'+'3'*64
        def command(args,**kwargs):
            return subprocess.run(args,check=True,capture_output=True,text=True,**kwargs).stdout.strip()
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            build = root / 'build'
            build.mkdir()
            arch = command(['docker','version','--format','{{.Server.Arch}}'])
            environment = dict(os.environ,CGO_ENABLED='0',GOOS='linux',GOARCH=arch)
            command(['go','build','-trimpath','-ldflags','-X main.version=v9.0.0 -X main.commit='+commit,'-o',str(build/'migrate'),'./cmd/migrate'],env=environment)
            (build/'apartbot').write_text('#!/bin/sh\nif [ "${1:-}" = "--version" ]; then echo "apartbot v9.0.0 ('+commit+')"; exit; fi\necho "version=v9.0.0 commit='+commit+'" >&2\nif [ "${FIXTURE_FAIL_START:-}" = "yes" ]; then exit 1; fi\necho "Telegram bot ready; starting long polling" >&2\necho "Telegram account ready" >&2\nexec sleep 600\n')
            (build/'Dockerfile').write_text('FROM postgres:18\nCOPY migrate /usr/local/bin/migrate\nCOPY apartbot /usr/local/bin/apartbot\nRUN chmod 755 /usr/local/bin/apartbot /usr/local/bin/migrate\nENTRYPOINT ["/usr/local/bin/apartbot"]\n')
            command(['docker','build','-q','-t',image,str(build)])
            paths = deploy.Paths(root,owner=os.getuid(),session_owner=os.getuid(),project=project)
            for parent in [paths.config.parent,paths.compose.parent,paths.session]:
                parent.mkdir(parents=True,exist_ok=True)
            shutil.copyfile('compose.production.yaml',paths.compose)
            paths.compose.chmod(0o644)
            (paths.session/'account.json').write_text('{}')
            (paths.session/'account.json').chmod(0o600)
            try:
                command(['docker','run','--rm','-d','--name',database,'-e','POSTGRES_PASSWORD=ci-test-only','postgres:18'])
                for attempt in range(60):
                    result = subprocess.run(['docker','exec',database,'pg_isready','-h','127.0.0.1','-U','postgres'],capture_output=True)
                    if result.returncode == 0:
                        break
                else:
                    self.fail('Fixture PostgreSQL did not become ready')
                command(['docker','exec',database,'psql','-U','postgres','-c','CREATE DATABASE wohnzilla'])
                address = command(['docker','inspect','--format','{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}',database])
                paths.config.write_text('DATABASE_URL=postgresql://postgres:ci-test-only@'+address+':5432/wohnzilla?sslmode=disable\n')
                paths.config.chmod(0o600)

                def execute(args,**kwargs):
                    args = list(args)
                    if args[0] == 'runuser':
                        args = ['docker','exec',database,'psql','-U','postgres'] + args[args.index('--')+2:]
                    elif args[:2] == ['docker','pull']:
                        args = ['docker','image','inspect',image]
                    else:
                        args = [image if arg == reference else arg for arg in args]
                    environment = dict(kwargs.get('env') or os.environ)
                    if environment.get('WOHNZILLA_IMAGE') == reference:
                        environment['WOHNZILLA_IMAGE'] = image
                    kwargs['env'] = environment
                    result = subprocess.run(args,**kwargs)
                    if args[:2] == ['docker','inspect'] and result.returncode == 0:
                        info = json.loads(result.stdout)
                        for container in info:
                            if container['Config']['Image'] == image:
                                container['Config']['Image'] = reference
                        result.stdout = json.dumps(info)
                    return result

                registry = root/'registry'
                registry.mkdir()
                plugins = json.loads(command(['docker','info','--format','{{json .ClientInfo.Plugins}}']))
                plugin_directories = sorted({str(Path(plugin['Path']).parent) for plugin in plugins})
                (registry/'config.json').write_text(json.dumps({'cliPluginsExtraDirs':plugin_directories}))
                runtime = deploy.Runtime(paths,registry,command=execute)
                target = deploy.release('v9.0.0',commit,reference)
                engine = deploy.Deployment(paths,runtime)
                engine.apply(target)
                state = paths.state.read_bytes()
                current = json.loads(state)['current']
                self.assertGreater(len(current['schema']),0)
                self.assertEqual(command(['docker','exec',database,'psql','-U','postgres','-d','wohnzilla','-Atc',"SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename='users'"]),'1')
                engine.apply(target)
                self.assertEqual(paths.state.read_bytes(),state)
                output = io.StringIO()
                self.assertNotEqual(deploy.main(['deploy','v9.0.0',commit,'bad'],io.StringIO('{}'),output,io.StringIO()),0)
            finally:
                subprocess.run(['docker','compose','-p',project,'-f',str(paths.compose),'down'],env=dict(os.environ,WOHNZILLA_IMAGE=image,WOHNZILLA_ENV_FILE=str(paths.config),WOHNZILLA_SESSION_DIR=str(paths.session)),capture_output=True)
                subprocess.run(['docker','stop',database],capture_output=True)
