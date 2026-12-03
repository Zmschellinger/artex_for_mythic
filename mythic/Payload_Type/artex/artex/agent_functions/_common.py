"""Shared helpers for the Artex Mythic commands."""

from __future__ import annotations

import json
import shlex
from abc import abstractmethod
from typing import Any, Iterable

from mythic_container.MythicCommandBase import (
    CommandBase,
    CommandParameter,
    ParameterGroupInfo,
    ParameterType,
    TaskArguments,
)
from mythic_container.MythicRPC import (
    MythicRPCResponseCreateMessage,
    SendMythicRPCResponseCreate,
)
from mythic_container.logging import logger

# Mythic stores task output as base64 chunks; keep each write comfortably small.
_MAX_CHUNK = 80_000


async def emit(task_id: int, text: str) -> None:
    """Write text to a Mythic task's output, splitting large payloads."""
    data = text if text is not None else ""
    if not data.endswith("\n"):
        data += "\n"
    for start in range(0, len(data), _MAX_CHUNK):
        chunk = data[start:start + _MAX_CHUNK]
        try:
            result = await SendMythicRPCResponseCreate(
                MythicRPCResponseCreateMessage(TaskID=task_id, Response=chunk)
            )
        except Exception as exc:  # noqa: BLE001
            logger.error("Failed to send task response: %s", exc)
            return
        if not result.Success:
            logger.error("Mythic rejected task response: %s", result.Error)
            return


def json_text(value: Any) -> str:
    try:
        return json.dumps(value, indent=2, sort_keys=False, default=str)
    except (TypeError, ValueError):
        return str(value)


def clip(text: str, limit: int = 100_000) -> str:
    if text is None:
        return ""
    if len(text) <= limit:
        return text
    return text[:limit] + f"\n... truncated {len(text) - limit} characters ..."


def table(rows: Iterable[Iterable[Any]], headers: list[str]) -> str:
    """Render a simple aligned text table (no external dependencies)."""
    grid = [["" if c is None else str(c) for c in row] for row in rows]
    widths = [len(h) for h in headers]
    for row in grid:
        for i, cell in enumerate(row):
            if i < len(widths):
                widths[i] = max(widths[i], len(cell))

    def render(row: list[str]) -> str:
        cells = []
        for i, cell in enumerate(row):
            width = widths[i] if i < len(widths) else len(cell)
            cells.append(cell.ljust(width))
        return "  ".join(cells).rstrip()

    lines = [render(headers), "  ".join("-" * w for w in widths)]
    lines.extend(render(row) for row in grid)
    return "\n".join(lines)


def as_int(value: Any, default: int = 0) -> int:
    if value is None or value == "":
        return default
    try:
        return int(str(value).strip())
    except (TypeError, ValueError):
        return default


def as_str(value: Any, default: str = "") -> str:
    if value is None:
        return default
    return str(value).strip()


class ArtexArguments(TaskArguments):
    """Argument parser that accepts the Mythic modal (JSON) or a CLI string.

    Declared arguments are populated in order from bare positional values, and
    ``--name value`` / ``name=value`` are also accepted.
    """

    def __init__(self, command_line, **kwargs):
        super().__init__(command_line, **kwargs)
        self.args = self.build_args()

    def build_args(self) -> list[CommandParameter]:  # pragma: no cover - overridden
        return []

    async def parse_arguments(self) -> None:
        raw = (self.command_line or "").strip()
        if not raw:
            return
        if raw.startswith("{"):
            self.load_args_from_json_string(raw)
            return

        tokens = shlex.split(raw)
        positional: list[str] = []
        i = 0
        while i < len(tokens):
            token = tokens[i]
            if token.startswith("-") and token not in {"-", "--"}:
                key = token.lstrip("-")
                if "=" in key:
                    key, value = key.split("=", 1)
                    self.set_arg(key, value)
                elif i + 1 < len(tokens) and not tokens[i + 1].startswith("-"):
                    self.set_arg(key, tokens[i + 1])
                    i += 1
                else:
                    self.set_arg(key, "true")
            elif "=" in token:
                key, value = token.split("=", 1)
                self.set_arg(key, value)
            else:
                positional.append(token)
            i += 1

        if positional:
            names = [arg.name for arg in self.args]
            for name, value in zip(names, positional):
                if self.get_arg(name) in (None, ""):
                    self.set_arg(name, value)

    async def parse_dictionary(self, dictionary_arguments) -> None:
        self.load_args_from_dictionary(dictionary_arguments)


class ArtexCommand(CommandBase):
    """Base command for the Artex service agent.

    Declared abstract so the Mythic service registration loop does not treat the
    base class itself as a registered command; every concrete command overrides
    ``create_go_tasking``.
    """

    supported_payload_types = ["artex"]
    script_only = True
    needs_admin = False
    version = 1
    author = "@artex"

    @abstractmethod
    async def create_go_tasking(self, taskData):
        raise NotImplementedError

    async def fail(self, task_id: int, response, message: str):
        await emit(task_id, f"[!] {message}")
        response.Success = False
        response.Completed = True
        response.TaskStatus = "Error: Artex request failed"
        return response


def string_arg(name: str, description: str, default: str = "",
               required: bool = False) -> CommandParameter:
    return CommandParameter(
        name=name,
        type=ParameterType.String,
        description=description,
        default_value=default,
        parameter_group_info=[ParameterGroupInfo(required=required)],
    )


def number_arg(name: str, description: str, default: int = 0,
               required: bool = False) -> CommandParameter:
    return CommandParameter(
        name=name,
        type=ParameterType.Number,
        description=description,
        default_value=default,
        parameter_group_info=[ParameterGroupInfo(required=required)],
    )


def bool_arg(name: str, description: str, default: bool = False,
             required: bool = False) -> CommandParameter:
    return CommandParameter(
        name=name,
        type=ParameterType.Boolean,
        description=description,
        default_value=default,
        parameter_group_info=[ParameterGroupInfo(required=required)],
    )
