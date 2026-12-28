"""Point an Antigravity conversation at a new directory: antigravity.py <conversation.db> <directory>."""

import sqlite3
import sys

VARINT, FIXED64, BYTES, FIXED32 = 0, 1, 2, 5


def read_varint(data: bytes, at: int) -> tuple[int, int]:
    value = shift = 0
    while True:
        byte = data[at]
        at += 1
        value |= (byte & 127) << shift
        shift += 7
        if byte < 128:
            return value, at


def varint(value: int) -> bytes:
    out = bytearray()
    while value > 127:
        out.append(value & 127 | 128)
        value >>= 7
    out.append(value)
    return bytes(out)


def first_field(message: bytes) -> bytes:
    tag, at = read_varint(message, 0)
    if tag != 1 << 3 | BYTES:
        raise ValueError("the first field isn't a workspace")
    size, at = read_varint(message, at)
    return message[at : at + size]


def replace(message: bytes, old: bytes, new: bytes) -> bytes:
    if message == old or message.startswith(old + b"/"):
        return new + message[len(old) :]
    if old not in message:
        return message
    out = bytearray()
    at = 0
    while at < len(message):
        start = at
        tag, at = read_varint(message, at)
        kind = tag & 7
        if kind == BYTES:
            size, at = read_varint(message, at)
            value = replace(message[at : at + size], old, new)
            at += size
            out += varint(tag) + varint(len(value)) + value
            continue
        if kind == VARINT:
            _, at = read_varint(message, at)
        elif kind == FIXED64:
            at += 8
        elif kind == FIXED32:
            at += 4
        else:
            raise ValueError(f"unknown wire type {kind}")
        out += message[start:at]
    return bytes(out)


def main() -> None:
    path, directory = sys.argv[1:]
    with sqlite3.connect(path) as conversation:
        rows = conversation.execute("select id, data from trajectory_metadata_blob").fetchall()
        for row, data in rows:
            old = first_field(first_field(data))
            if not old.startswith(b"file://"):
                raise ValueError("the workspace isn't a directory")
            moved = replace(data, old, b"file://" + directory.encode())
            conversation.execute(
                "update trajectory_metadata_blob set data = ? where id = ?", (moved, row)
            )
    conversation.close()


try:
    main()
except (ValueError, IndexError, sqlite3.Error) as error:
    sys.exit(f"antigravity.py: {error}")
