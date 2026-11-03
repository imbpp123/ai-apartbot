#!/usr/bin/env python3
"""Require a stable release tag that points to a commit on origin/main."""

import subprocess
import sys

from deploy import DeployError, release


def check(version,commit):
    release(version,commit,'ghcr.io/imbpp123/wohnzilla@sha256:'+'0'*64)
    tagged = subprocess.check_output(['git','rev-parse','--verify','refs/tags/'+version+'^{commit}'],text=True,stderr=subprocess.DEVNULL).strip()
    if tagged != commit:
        raise DeployError('Release tag points to another commit')
    subprocess.run(['git','merge-base','--is-ancestor',commit,'refs/remotes/origin/main'],check=True,capture_output=True)


def main(args):
    try:
        if len(args) != 2:
            raise DeployError('Expected release version and full commit')
        check(*args)
    except (DeployError,OSError,subprocess.SubprocessError):
        print('Release must be stable and point to a main commit',file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
