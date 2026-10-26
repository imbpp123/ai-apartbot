import argparse
import asyncio
import sys

from apartbot.bootstrap import Application
from apartbot.config import ConfigurationError, Settings


class CommandLine:
    def run(self, argv: list[str] | None = None) -> int:
        parser = argparse.ArgumentParser(prog="apartbot", description="Apartbot MVP 1")
        commands = parser.add_subparsers(dest="command", required=True)
        commands.add_parser("chat", help="Start the local search dialog")
        parser.parse_args(argv)
        try:
            settings = Settings.from_env()
        except ConfigurationError as error:
            print(str(error), file=sys.stderr)
            return 2
        try:
            asyncio.run(Application().run(settings))
        except KeyboardInterrupt:
            return 0
        return 0


def main() -> int:
    return CommandLine().run()


if __name__ == "__main__":
    sys.exit(main())
