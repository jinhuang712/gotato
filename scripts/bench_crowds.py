"""Give prompts to each harness as an app over it does, for scripts/bench_many.py.

A harness holds its Sessions in one service where it has one, and in a process for
each Session where it has none.
"""

import base64
import contextlib
import http.client
import json
import socket
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

from bench_ear import STOP_WITHIN_S, Ear
from bench_harness import READY_WITHIN_S, daemon_socket, wait_for

PROMPT = "Tell me how a harness works, in a few paragraphs."
MODEL = "bench/bench"  # the provider and its model


def free_port():
    """Ask the OS for an available loopback port for the test provider."""
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        return probe.getsockname()[1]


def end(processes):
    """Ask processes to end, and kill those that take too long."""
    for process in processes:
        process.terminate()
    until = time.monotonic() + READY_WITHIN_S
    for process in processes:
        try:
            process.wait(max(0, until - time.monotonic()))
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(READY_WITHIN_S)


class Crowd:
    """One harness with many Sessions, all in one folder."""

    how = "one process for each Session"

    def __init__(self, harness, folder, port):
        """Remember the harness and where its provider listens."""
        self.harness, self.folder = harness, folder
        self.url = f"http://127.0.0.1:{port}"
        self.started = []
        self.ear = Ear()

    def setting(self, name, value):
        """Write a file of settings into the home of the harness."""
        path = self.harness.home / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(value if isinstance(value, str) else json.dumps(value))

    def within(self, command):
        """Return the command that starts another where the harness is to run."""
        return command

    def start(self, command, stdout=subprocess.DEVNULL):
        """Start a process of the harness that takes lines."""
        process = subprocess.Popen(
            self.within(command),
            cwd=self.folder,
            env=self.harness.env() | self.around(),
            stdin=subprocess.PIPE,
            stdout=stdout,
            stderr=subprocess.DEVNULL,
        )
        self.started.append(process)
        return process

    def around(self):
        """Add to the environment of the harness."""
        return {}

    def settle(self):
        """Name the provider in the settings of the harness."""

    def once(self):
        """Return the command that answers one prompt and leaves."""
        raise NotImplementedError

    def open(self):
        """Start the service, where the harness has one."""

    def send(self):
        """Give a new Session the prompt."""
        raise NotImplementedError

    def close(self):
        """End what was started, and then stop to listen."""
        try:
            end(self.started)
        finally:
            self.ear.close()
            for process in self.started:
                with contextlib.suppress(OSError):
                    process.stdin.close()


def _tell(process, body):
    process.stdin.write(json.dumps(body).encode() + b"\n")
    process.stdin.flush()


class Service(Crowd):
    """A harness whose Sessions live in one service that takes calls."""

    def join(self):
        """Find the service of this home, which may be that of an app."""
        raise NotImplementedError

    def create(self):
        """Create a Session, and return its ID."""
        raise NotImplementedError

    def prompt(self, session):
        """Give a Session the prompt."""
        raise NotImplementedError

    def _listen(self, link, path, head):
        """Follow a stream from its first byte, once its response has a head."""
        try:
            link.request("GET", path, headers=head)
            said = b""
            while b"\r\n\r\n" not in said:
                if not (more := link.sock.recv(4096)):
                    raise ConnectionError(f"{path} gave no answer")
                said += more
            if said.split(None, 2)[1] != b"200":
                raise SystemExit(f"{self.harness.id} {path}: {said!r}")
        except BaseException:
            link.close()
            raise
        self.ear.follow(link.sock, said)


class Claude(Crowd):
    """Claude Code, which its SDK runs as one command for each Session."""

    def around(self):
        """Point it at the provider."""
        return {"ANTHROPIC_BASE_URL": self.url}

    def once(self):
        """Print the answer."""
        return [self.harness.program, "-p", PROMPT, "--model", "bench"]

    def send(self):
        """Start a command and keep its input open."""
        lines = ["--input-format", "stream-json", "--output-format", "stream-json"]
        flags = [*lines, "--verbose", "--include-partial-messages", "--model", "bench"]
        process = self.start([self.harness.program, "-p", *flags], subprocess.PIPE)
        self.ear.follow(process.stdout)
        content = [{"type": "text", "text": PROMPT}]
        _tell(
            process, {"type": "user", "message": {"role": "user", "content": content}}
        )


def pi_models(url):
    """Name the provider as the tools of Pi do."""
    served = {"baseUrl": f"{url}/v1", "api": "openai-completions"}
    served |= {"apiKey": "none", "models": [{"id": "bench"}]}
    return {"providers": {"bench": served}}


class Pi(Crowd):
    """Pi in its RPC mode, which holds one Session."""

    def settle(self):
        """Name the provider."""
        self.setting(".pi/agent/models.json", pi_models(self.url))

    def once(self):
        """Print the answer."""
        return [self.harness.program, "--print", "--model", MODEL, PROMPT]

    def send(self):
        """Start a command and keep its input open."""
        command = [self.harness.program, "--mode", "rpc", "--model", MODEL]
        process = self.start(command, subprocess.PIPE)
        self.ear.follow(process.stdout)
        _tell(process, {"type": "prompt", "message": PROMPT})


class Codex(Crowd):
    """The app server of Codex, which its desktop app starts too."""

    how = "one app server"
    reader = None

    def settle(self):
        """Name the provider."""
        provider = (
            f'name = "bench"\nbase_url = "{self.url}/v1"\nwire_api = "responses"\n'
        )
        model = 'model = "bench"\nmodel_provider = "bench"\napproval_policy = "never"\n'
        self.setting(
            ".codex/config.toml", f"{model}\n[model_providers.bench]\n{provider}"
        )

    def once(self):
        """Execute the prompt without a stored session."""
        flags = ["--skip-git-repo-check", "--ephemeral"]
        return [self.harness.program, "exec", *flags, PROMPT]

    def open(self):
        """Start it and introduce the client."""
        self.server = self.start([self.harness.program, "app-server"], subprocess.PIPE)
        self.asked, self.answers = 0, {}
        self.reader = threading.Thread(target=self._read, daemon=True)
        self.reader.start()
        about = {"name": "bench", "title": "bench", "version": "1"}
        self._ask("initialize", {"clientInfo": about})
        _tell(self.server, {"method": "initialized"})

    def close(self):
        """End the server, and with it the reader."""
        super().close()
        if self.reader:
            self.reader.join(STOP_WITHIN_S)

    def _read(self):
        with self.server.stdout as lines:
            for line in lines:
                self.ear.note(line)
                if line.startswith(b'{"method"'):
                    continue  # no answer, as nearly every line
                said = json.loads(line)
                if "id" in said and "method" not in said:
                    self.answers[said["id"]] = said

    def _ask(self, method, params):
        self.asked += 1
        number = self.asked
        _tell(self.server, {"id": number, "method": method, "params": params})
        said = wait_for(lambda: self.answers.get(number))
        if "error" in said:
            raise SystemExit(f"codex {method}: {said['error']}")
        return said["result"]

    def send(self):
        """Start a thread and its turn."""
        thread = self._ask("thread/start", {"cwd": str(self.folder)})["thread"]["id"]
        said = [{"type": "text", "text": PROMPT}]
        self._ask("turn/start", {"threadId": thread, "input": said})


class OpenCode(Service):
    """The server of OpenCode, which its desktop app starts too."""

    how = "one server"

    def settle(self):
        """Name the provider."""
        served = {"package": "@ai-sdk/openai-compatible", "name": "bench"}
        served |= {"settings": {"baseURL": f"{self.url}/v1", "apiKey": "none"}}
        served |= {"models": {"bench": {"name": "bench"}}}
        self.setting(".config/opencode/opencode.json", {"providers": {"bench": served}})

    def once(self):
        """Run with a private server, which ends with the command."""
        return [self.harness.program, "run", "--standalone", "--model", MODEL, PROMPT]

    def open(self):
        """Start it and follow its events."""
        # Its usual port may be taken by the service of the person who measures.
        self.setting(".config/opencode/service.json", {"port": free_port()})
        self.start([self.harness.program, "serve", "--service"])
        self.join()
        where = urllib.parse.urlsplit(self.at).netloc
        link = http.client.HTTPConnection(where, timeout=READY_WITHIN_S)
        self._listen(link, "/api/event", self.head | {"Connection": "close"})

    def join(self):
        """Find where the service of this home says that it listens."""
        said = self.harness.home / ".local" / "state" / "opencode" / "service.json"
        found = json.loads(wait_for(lambda: said.exists() and said.read_text()))
        name = f"opencode:{found.get('password', '')}".encode()
        key = f"Basic {base64.b64encode(name).decode()}"
        self.head = {"Authorization": key, "Content-Type": "application/json"}
        self.at = found["url"]
        wait_for(self._ready)

    def _ready(self):
        """Say whether it takes calls, which it does a moment after it listens."""
        with contextlib.suppress(urllib.error.URLError):
            return self._call("/api/session").status == http.client.OK

    def _call(self, path, body=None):
        sent = None if body is None else json.dumps(body).encode()
        asked = urllib.request.Request(self.at + path, sent, self.head)
        return urllib.request.urlopen(asked, timeout=READY_WITHIN_S)

    def send(self):
        """Create a Session and give it the prompt."""
        self.prompt(self.create())

    def create(self):
        """Create a Session in the folder."""
        model = {"id": "bench", "providerID": "bench"}
        where = {"directory": str(self.folder)}
        made = json.load(
            self._call("/api/session", {"model": model, "location": where})
        )
        return made["data"]["id"]

    def prompt(self, session):
        """Send the prompt."""
        self._call(f"/api/session/{session}/prompt", {"text": PROMPT}).read()


class Gotato(Service):
    """The Daemon of Gotato, which its desktop app starts too."""

    how = "one Daemon"
    head = {"Content-Type": "application/json"}

    def settle(self):
        """Name the provider."""
        model = {"window": 200_000, "name": "bench"}
        served = {"wire": "openai-chat-completions", "models": {"bench": model}}
        served |= {"endpoint": f"{self.url}/v1/chat/completions", "key": "BENCH_KEY"}
        self.setting(".config/gotato/models.json", {"providers": {"bench": served}})
        self.setting(".config/gotato/env", "BENCH_KEY=none\n")

    def once(self):
        """Work inside the command, with no Daemon."""
        return [self.harness.program, "--temporary", "--model", MODEL, PROMPT]

    def open(self):
        """Start it."""
        self.start([self.harness.program, "daemon"])
        self.join()

    def join(self):
        """Find the socket of the Daemon."""
        self.at = str(daemon_socket(self.harness.home))

    def _link(self):
        link = http.client.HTTPConnection("daemon")
        link.sock = socket.socket(socket.AF_UNIX)
        link.sock.settimeout(READY_WITHIN_S)
        link.sock.connect(self.at)
        return link

    def _call(self, path, body=None):
        link = self._link()
        sent = None if body is None else json.dumps(body)
        link.request("GET" if body is None else "POST", path, sent, self.head)
        answer = link.getresponse()
        if answer.status >= http.client.BAD_REQUEST:
            raise SystemExit(f"gotato {path}: {answer.status} {answer.read()}")
        return answer

    def send(self):
        """Create a Session, follow it and give it the prompt."""
        session = self.create()
        self._listen(self._link(), f"/v1/sessions/{session}/stream", self.head)
        self.prompt(session)

    def create(self):
        """Create a Session in the folder."""
        made = json.load(
            self._call("/daemon/v1/sessions", {"workspace": str(self.folder)})
        )
        return made["id"]

    def prompt(self, session):
        """Send the prompt, with the model that answers it."""
        asked = {"text": PROMPT, "model": MODEL}
        self._call(f"/daemon/v1/sessions/{session}/prompt", asked).read()


CROWDS = {
    "gotato": Gotato,
    "claude": Claude,
    "codex": Codex,
    "opencode": OpenCode,
    "pi": Pi,
}
