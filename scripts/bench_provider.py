"""Answer every harness with the same reply at the same pace, on this machine.

A provider has a limit of calls per minute and a speed of its own, so with many
Sessions at once it would be measured in place of the harness. This one speaks
the three APIs that the harnesses use. A request that offers tools is the work of
a Session, and gets the long reply; one without tools asks for a title or the like
and gets two words.

Usage: scripts/bench_provider.py PORT
"""

import asyncio
import itertools
import json
import sys

PARAGRAPH_WORDS = 90
PACE = 50  # pieces of a reply per second
WORDS = (
    "The harness reads each piece as it comes, keeps it, and shows it to whoever "
    "follows the Session. It writes the whole message down once the reply ends. "
).split()
TITLE = ["A ", "title"]
COUNT = "/count"  # says how many long replies are on their way, and are done
DUE = "/due"  # says when each long reply is to end, and how late the server is
LENGTH = "/seconds/"  # sets for how long the next long replies stream
TOGETHER = "/together/"  # sets how many long replies must be there to begin
SPREAD_S = 10  # in which replies that wait for each other begin, as people's do
STRIDE = 0.618  # of it between two of them, so that no two go in step
TICK_S = 0.002  # between two looks at which pieces are due


def pieces(count):
    """Give the words of a long reply, with a paragraph now and then."""
    for number, word in zip(range(count), itertools.cycle(WORDS), strict=False):
        yield word + ("\n\n" if (number + 1) % PARAGRAPH_WORDS == 0 else " ")


def _data(body, event=""):
    named = f"event: {event}\n" if event else ""
    return f"{named}data: {json.dumps(body)}\n\n".encode()


class Chat:
    """OpenAI Chat Completions, for Gotato, OpenCode and Pi."""

    def _chunk(self, delta, reason=None, **more):
        choice = {"index": 0, "delta": delta, "finish_reason": reason}
        head = {"id": "r", "object": "chat.completion.chunk", "created": 1}
        return _data({**head, "model": "bench", "choices": [choice], **more})

    def begin(self):
        """Open the reply."""
        return self._chunk({"role": "assistant", "content": ""})

    def piece(self, text):
        """Carry one piece of it."""
        return self._chunk({"content": text})

    def end(self, _text, count):
        """Close it, with its usage."""
        usage = {"prompt_tokens": 9000, "completion_tokens": count}
        usage["total_tokens"] = sum(usage.values())
        return self._chunk({}, "stop", usage=usage) + b"data: [DONE]\n\n"


class Messages:
    """Anthropic Messages, for Claude Code."""

    def begin(self):
        """Open the reply and its one block."""
        usage = {"input_tokens": 9000, "output_tokens": 1}
        message = {"id": "m", "type": "message", "role": "assistant", "content": []}
        message |= {"model": "bench", "stop_reason": None, "usage": usage}
        block = {"type": "text", "text": ""}
        return self._said("message_start", message=message) + self._said(
            "content_block_start", index=0, content_block=block
        )

    def _said(self, kind, **body):
        return _data({"type": kind, **body}, kind)

    def piece(self, text):
        """Carry one piece of it."""
        delta = {"type": "text_delta", "text": text}
        return self._said("content_block_delta", index=0, delta=delta)

    def end(self, _text, count):
        """Close the block and the reply, with its usage."""
        delta = {"stop_reason": "end_turn", "stop_sequence": None}
        usage = {"output_tokens": count}
        return (
            self._said("content_block_stop", index=0)
            + self._said("message_delta", delta=delta, usage=usage)
            + self._said("message_stop")
        )


class Responses:
    """OpenAI Responses, for Codex."""

    def _said(self, kind, **body):
        return _data({"type": kind, **body}, kind)

    def _item(self, text, status):
        part = {"type": "output_text", "text": text, "annotations": []}
        content = [part] if text else []
        item = {"type": "message", "id": "i", "role": "assistant", "status": status}
        return {**item, "content": content}

    def begin(self):
        """Open the reply and its one message."""
        response = {"id": "r", "status": "in_progress", "output": []}
        item = self._item("", "in_progress")
        return self._said("response.created", response=response) + self._said(
            "response.output_item.added", output_index=0, item=item
        )

    def piece(self, text):
        """Carry one piece of it."""
        where = {"item_id": "i", "output_index": 0, "content_index": 0}
        return self._said("response.output_text.delta", **where, delta=text)

    def end(self, text, count):
        """Close the message and the reply, with its usage."""
        item = self._item(text, "completed")
        usage = {"input_tokens": 9000, "output_tokens": count}
        usage |= {"total_tokens": 9000 + count}
        usage |= {"input_tokens_details": {"cached_tokens": 0}}
        response = {"id": "r", "status": "completed", "output": [item], "usage": usage}
        return self._said(
            "response.output_item.done", output_index=0, item=item
        ) + self._said("response.completed", response=response)


WIRES = {
    "/chat/completions": Chat(),
    "/messages": Messages(),
    "/responses": Responses(),
}


class Reply:
    """The pieces of one reply on their way to a harness."""

    def __init__(self, writer, frames, began):
        """Send the first piece at the moment it began."""
        self.writer, self.frames, self.began = writer, frames, began
        self.sent, self.over = 0, asyncio.Event()

    def send(self, now):
        """Write every piece that is due, and say when the last one went."""
        due = min(int((now - self.began) * PACE) + 1, len(self.frames))
        if due > self.sent:
            self.writer.write(b"".join(self.frames[self.sent : due]))
            self.sent = due
        if self.sent == len(self.frames) or self.writer.is_closing():
            self.over.set()
        return self.over.is_set()


class Provider:
    """The server, which counts the long replies."""

    def __init__(self):
        """Start with none, and with long replies of one word."""
        self.last(0)
        self.open = self.done = 0
        self.together, self.all_here = 1, asyncio.Event()
        self.due, self.late, self.replies = {}, 0.0, []

    def last(self, seconds):
        """Set for how long the next long replies stream."""
        self.immediate = seconds == 0
        self.words = [*pieces(max(1, seconds * PACE))]
        self.long = {
            wire: [wire.piece(word) for word in self.words] for wire in WIRES.values()
        }

    async def answer(self, reader, writer):
        """Serve one request and close the connection."""
        try:
            head = (await reader.readuntil(b"\r\n\r\n")).decode()
            path = head.split(" ", 2)[1].split("?")[0]
            size = [
                line for line in head.lower().split("\r\n") if "content-length" in line
            ]
            body = await reader.readexactly(int(size[0].split(":")[1])) if size else b""
            wire = next((w for end, w in WIRES.items() if path.endswith(end)), None)
            if wire and body:
                await self._reply(writer, wire, json.loads(body))
            else:
                said = json.dumps(self._told(path)).encode()
                await self._send(writer, "application/json", said)
        except (ConnectionError, asyncio.IncompleteReadError):
            pass  # the harness went away
        finally:
            writer.close()

    def _told(self, path):
        """Do what a path asks for, and return what it tells."""
        if path.startswith(LENGTH):
            self.last(int(path.removeprefix(LENGTH)))
        if path.startswith(TOGETHER):
            self.together = int(path.removeprefix(TOGETHER))
        if path == DUE:
            return {"due": self.due, "late": self.late}
        if path == COUNT:
            return {"open": self.open, "done": self.done}
        return {"data": []}

    async def pace(self):
        """Send what is due in all replies, and note how late that was.

        One loop serves them all, since a timer for each piece of hundreds of
        replies would make the provider the slow one.
        """
        clock = asyncio.get_running_loop()
        while True:
            asleep = clock.time()
            await asyncio.sleep(TICK_S)
            now = clock.time()
            self.late = max(self.late, now - asleep - TICK_S)
            self.replies = [reply for reply in self.replies if not reply.send(now)]

    async def _begin(self, count):
        """Wait until enough long replies are there, and say when to send each piece."""
        number = len(self.due)
        self.due[number] = None
        if self.open >= self.together:
            self.all_here.set()
        await self.all_here.wait()
        began = asyncio.get_running_loop().time()
        if self.together > 1:
            began += number * STRIDE % 1 * SPREAD_S
        self.due[number] = began + count / PACE
        return number, began

    async def _send(self, writer, kind, body=b""):
        head = f"HTTP/1.1 200 OK\r\ncontent-type: {kind}\r\nconnection: close\r\n\r\n"
        writer.write(head.encode() + body)
        await writer.drain()

    async def _reply(self, writer, wire, asked):
        await self._send(writer, "text/event-stream", wire.begin())
        clock = asyncio.get_running_loop()
        works, began = bool(asked.get("tools")), clock.time()
        said, frames = TITLE, [wire.piece(word) for word in TITLE]
        self.open += works
        try:
            immediate = self.immediate and self.together == 1
            if works:
                number, began = await self._begin(0 if immediate else len(self.words))
                said = [*self.words, f"end{number}end"]
                frames = [*self.long[wire], wire.piece(said[-1])]
            if immediate:
                # The start trial includes a local round trip, with no delay between frames.
                writer.write(b"".join(frames))
            else:
                reply = Reply(writer, frames, began)
                self.replies.append(reply)
                await reply.over.wait()
            writer.write(wire.end("".join(said), len(said)))
            await writer.drain()
            self.done += works
        finally:
            self.open -= works


async def main(port):
    """Serve until the process is told to stop."""
    provider = Provider()
    server = await asyncio.start_server(
        provider.answer, "127.0.0.1", port, limit=2**24, backlog=1024
    )
    async with server, asyncio.TaskGroup() as tasks:
        tasks.create_task(provider.pace())
        tasks.create_task(server.serve_forever())


if __name__ == "__main__":
    asyncio.run(main(int(sys.argv[1])))
