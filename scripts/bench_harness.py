"""Say how each agent harness runs one task, serves many and opens its TUI.

Every harness starts in an empty home of its own, with the provider's key in
its environment and no file, plugin or rule of the person who measures. A
harness then shows what it costs by itself, on every machine alike.
"""

import contextlib
import json
import os
import pathlib
import re
import shutil
import subprocess
import time
import urllib.error
import urllib.request
from collections.abc import Iterator
from typing import Any, NamedTuple

PROVIDER = "opencode-go"
MODEL = "deepseek-v4.1-flash"
GATEWAY = "https://opencode.ai/inference/go"
KEY = "OPENCODE_API_KEY"
READY_WITHIN_S = 30
TASK = (
    "Read list.txt, then write sorted.md with its three words in reverse "
    "alphabetical order as a Markdown list. Reply with one sentence."
)

CODEX_CONFIG = f"""\
model = "{MODEL}"
model_provider = "opencode_go"
approval_policy = "never"

[model_providers.opencode_go]
name = "OpenCode Go"
base_url = "{GATEWAY}/openai/v1"
env_key = "{KEY}"
wire_api = "responses"
"""


class Tokens(NamedTuple):
    """The tokens of a whole task, the cached ones counted in the prompt."""

    prompt: int
    cached: int
    output: int


def code_version():
    """Name the last commit that changed Gotato's code, its tests aside."""
    code = ["*.go", "*go.mod", "*go.sum", ":(exclude)*_test.go"]
    said = subprocess.run(
        ["git", "log", "-1", "--format=%h", "--abbrev=8", "--", *code],
        cwd=pathlib.Path(__file__).parent.parent,
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    return said.strip()


def provider_key():
    """Read the key from the environment, or from Gotato's own key file."""
    if os.environ.get(KEY):
        return os.environ[KEY]
    path = pathlib.Path.home() / ".config" / "gotato" / "env"
    for line in path.read_text(encoding="utf-8").splitlines():
        name, _, value = line.partition("=")
        if name == KEY:
            return value.strip()
    raise SystemExit(f"{KEY} is neither in the environment nor in {path}")


def _json_lines(log):
    """Yield each JSON object that stands on a line of its own."""
    for line in log.splitlines():
        if line.startswith("{"):
            yield json.loads(line)


def _sum(usages, prompt, cached, output):
    """Add up usages; prompt names every field that is part of the prompt."""

    def total(fields):
        return sum(usage.get(field) or 0 for usage in usages for field in fields)

    return Tokens(total(prompt), total([cached]), total([output]))


class Harness:
    """One agent harness: its command, its empty home and its log."""

    id = ""

    def __init__(self, homes, program=None, key=None):
        """Give the harness a home of its own under homes, and a provider's key."""
        self.program = program or shutil.which(self.id)
        if not self.program:
            raise SystemExit(f"{self.id} is not on the PATH")
        self.home = homes / self.id
        self.home.mkdir()
        self.key = key or provider_key()

    def version(self):
        """Ask the program for its version."""
        said = subprocess.run(
            [self.program, "--version"], capture_output=True, text=True, check=True
        ).stdout
        return re.findall(r"v?\d+\.\d+\.\d+", said)[0]

    def env(self):
        """Return the whole environment of the harness, with nothing inherited."""
        kept = ("PATH", "USER", "LANG", "TMPDIR", "SHELL")
        return {
            **{name: os.environ[name] for name in kept if name in os.environ},
            "HOME": str(self.home),
            "TERM": "xterm-256color",
            "COLORTERM": "truecolor",
            KEY: self.key,
        }

    def one_task(self):
        """Return the command that works a task and leaves nothing running."""
        raise NotImplementedError

    def shared_task(self, _server):
        """Return the command that works a task beside others of its kind."""
        return self.one_task()

    def tui(self, _folder):
        """Return the command that opens the terminal interface in a folder."""
        return [self.program]

    def tokens(self, log):
        """Read the tokens of a task from what its command printed."""
        raise NotImplementedError

    @contextlib.contextmanager
    def server(self, _log) -> Iterator[Any]:
        """Yield the running server, or None when each task is on its own."""
        yield None


class Gotato(Harness):
    """Gotato's own command, which shares one Daemon between its clients."""

    id = "gotato"

    def version(self):
        """Name the revision of its code."""
        return code_version()

    def _prompt(self, *flags):
        model = f"{PROVIDER}/{MODEL}"
        return [self.program, *flags, "--format", "json", "--model", model, TASK]

    def one_task(self):
        """Work the task inside the command, with no Daemon."""
        return self._prompt("--temporary")

    def shared_task(self, _server):
        """Send the task to the Daemon of this home."""
        return self._prompt()

    def tokens(self, log):
        """Read the usage of every Run in the one JSON result."""
        usages = [run["usage"] for run in json.loads(log)["runs"]]
        return _sum(usages, ["input_tokens"], "cache_read_tokens", "output_tokens")

    def socket(self):
        """Wait for the Daemon's socket, and return its path."""
        return daemon_socket(self.home)

    @contextlib.contextmanager
    def server(self, log):
        """Run the Daemon."""
        with serving([self.program, "daemon"], self, log) as daemon:
            self.socket()
            yield daemon


class Claude(Harness):
    """Claude Code, on the provider's Anthropic endpoint."""

    id = "claude"

    def env(self):
        """Point it at the provider, and let it call nobody else."""
        return super().env() | {
            "ANTHROPIC_BASE_URL": f"{GATEWAY}/anthropic",
            "ANTHROPIC_AUTH_TOKEN": self.key,
            "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
            "DISABLE_AUTOUPDATER": "1",
        }

    def one_task(self):
        """Print the answer of one prompt."""
        mode = ["--permission-mode", "acceptEdits", "--output-format", "json"]
        return [self.program, "-p", TASK, "--model", MODEL, *mode]

    def tui(self, folder):
        """Open the prompt, past the welcome and the question of trust."""
        known = {
            "hasCompletedOnboarding": True,
            "theme": "dark",
            "projects": {folder: {"hasTrustDialogAccepted": True}},
        }
        (self.home / ".claude.json").write_text(json.dumps(known), encoding="utf-8")
        return [self.program, "--model", MODEL]

    def tokens(self, log):
        """Read the usage of the result, whose input leaves the cached part out."""
        parts = [
            "input_tokens",
            "cache_read_input_tokens",
            "cache_creation_input_tokens",
        ]
        return _sum([json.loads(log)["usage"]], parts, parts[1], "output_tokens")


class Codex(Harness):
    """Codex CLI, on the provider's Responses endpoint."""

    id = "codex"

    def _configure(self, more=""):
        folder = self.home / ".codex"
        folder.mkdir(exist_ok=True)
        (folder / "config.toml").write_text(CODEX_CONFIG + more, encoding="utf-8")

    def one_task(self):
        """Execute one prompt without a stored session."""
        self._configure()
        flags = ["--skip-git-repo-check", "--ephemeral", "--sandbox", "workspace-write"]
        return [self.program, "exec", *flags, "--json", TASK]

    def tui(self, folder):
        """Open the prompt, past the sign-in and the question of trust."""
        self._configure(f'\n[projects."{folder}"]\ntrust_level = "trusted"\n')
        return [self.program]

    def tokens(self, log):
        """Read the usage of every completed turn."""
        usages = [d["usage"] for d in _json_lines(log) if d["type"] == "turn.completed"]
        return _sum(usages, ["input_tokens"], "cached_input_tokens", "output_tokens")


class OpenCodeServer(NamedTuple):
    """A running `opencode serve`: its process and where it answers."""

    pid: int
    url: str


class OpenCode(Harness):
    """OpenCode CLI, whose clients can share one server."""

    id = "opencode"

    def _run(self, *where):
        flags = [*where, "--auto", "--format", "json", "--model", f"{PROVIDER}/{MODEL}"]
        return [self.program, "run", *flags, TASK]

    def env(self):
        """Give the server and its clients one password."""
        return super().env() | {"OPENCODE_PASSWORD": "bench"}

    def one_task(self):
        """Run with a private server, which ends with the command."""
        return self._run("--standalone")

    def shared_task(self, server):
        """Send the task to the shared server."""
        return self._run("--server", server.url)

    def tui(self, _folder):
        """Open the prompt with a private server."""
        return [self.program, "--standalone"]

    def tokens(self, log):
        """Read the tokens of every step, whose input leaves the cached part out."""
        ended = [d["part"] for d in _json_lines(log) if d["type"] == "step_finish"]
        steps = [part["tokens"] | part["tokens"]["cache"] for part in ended]
        return _sum(steps, ["input", "read", "write"], "read", "output")

    @contextlib.contextmanager
    def server(self, log):
        """Run `opencode serve` on a free port."""
        command = [self.program, "serve", "--hostname", "127.0.0.1", "--port", "0"]
        with serving(command, self, log) as process:
            url = wait_for(lambda: _url_in(log))
            wait_for(lambda: answers(url))
            yield OpenCodeServer(process.pid, url)


class Pi(Harness):
    """Pi CLI."""

    id = "pi"

    def one_task(self):
        """Print the events of one prompt."""
        flags = ["--print", "--mode", "json", "--model", f"{PROVIDER}/{MODEL}"]
        return [self.program, *flags, TASK]

    def tokens(self, log):
        """Read the usage of every reply, whose input leaves the cached part out."""
        ended = [d["message"] for d in _json_lines(log) if d["type"] == "message_end"]
        usages = [said["usage"] for said in ended if said["role"] == "assistant"]
        return _sum(usages, ["input", "cacheRead", "cacheWrite"], "cacheRead", "output")


def wait_for(found):
    """Return the first true answer of found, or give up."""
    until = time.monotonic() + READY_WITHIN_S
    while time.monotonic() < until:
        if answer := found():
            return answer
        time.sleep(0.05)
    raise TimeoutError(f"no answer within {READY_WITHIN_S} s")


def daemon_socket(home):
    """Wait for the socket of the Gotato Daemon of a home, and return its path."""
    return wait_for(lambda: next((home / ".gotato" / "run").glob("*.sock"), None))


def _url_in(log):
    said = re.search(r"http://127\.0\.0\.1:\d+", log.read_text(encoding="utf-8"))
    return said and said.group()


def answers(url):
    """Say whether a server answers at url, a refusal included."""
    try:
        with urllib.request.urlopen(url, timeout=1):
            return True
    except urllib.error.HTTPError:
        return True
    except OSError:
        return False


@contextlib.contextmanager
def serving(command, harness, log):
    """Run a server of a harness until the block ends."""
    with log.open("w", encoding="utf-8") as said:
        process = subprocess.Popen(
            command, cwd=harness.home, env=harness.env(), stdout=said, stderr=said
        )
        try:
            yield process
        finally:
            process.terminate()
            process.wait()
